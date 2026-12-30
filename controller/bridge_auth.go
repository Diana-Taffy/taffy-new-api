package controller

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/gin-gonic/gin"
)

const (
	bridgeTimestampHeader = "X-Taffy-Bridge-Timestamp"
	bridgeSignatureHeader = "X-Taffy-Bridge-Signature"
	bridgeMaxBodyBytes    = 16 << 10
)

type bridgeLoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	TotpCode string `json:"totp_code,omitempty"`
}

// ComputeBridgeSignature computes the HMAC-SHA256 hex digest over timestamp + "\n" + body.
func ComputeBridgeSignature(secret, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("\n"))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func verifyBridgeHMAC(secret, timestampHeader, signatureHeader string, body []byte, now time.Time) bool {
	if secret == "" || timestampHeader == "" || signatureHeader == "" {
		return false
	}
	ts, err := strconv.ParseInt(strings.TrimSpace(timestampHeader), 10, 64)
	if err != nil {
		return false
	}
	diff := now.Unix() - ts
	if diff < 0 {
		diff = -diff
	}
	if time.Duration(diff)*time.Second > setting.BridgeMaxClockSkew {
		return false
	}
	expected := ComputeBridgeSignature(secret, strings.TrimSpace(timestampHeader), body)
	provided := strings.ToLower(strings.TrimSpace(signatureHeader))
	return hmac.Equal([]byte(expected), []byte(provided))
}

// BridgeLogin authenticates a New API user on behalf of the isolated companion
// open-ai-canvas service and mints a short-lived, least-privilege PAT (`nap_...`).
//
// Security boundaries:
// - Fail-closed unless BRIDGE_AUTH_SECRET is configured.
// - Requires replay-protected HMAC-SHA256 signature over timestamp + raw body.
// - Enforces user password hash, enabled status, and 2FA if configured.
// - Never issues a full dashboard session cookie or admin/security scopes.
func BridgeLogin(c *gin.Context) {
	secret := setting.GetBridgeAuthSecret()
	if secret == "" {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"success": false,
			"message": "Bridge authentication is not configured",
		})
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, bridgeMaxBodyBytes)
	rawBody, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "Invalid request body",
		})
		return
	}

	if !verifyBridgeHMAC(secret, c.GetHeader(bridgeTimestampHeader), c.GetHeader(bridgeSignatureHeader), rawBody, time.Now()) {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "Invalid bridge signature",
		})
		return
	}

	if !requirePasswordLogin(c) {
		return
	}

	var req bridgeLoginRequest
	if err := json.Unmarshal(rawBody, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "Invalid parameters",
		})
		return
	}

	username := strings.TrimSpace(req.Username)
	password := req.Password
	if username == "" || password == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "Invalid parameters",
		})
		return
	}

	user := model.User{
		Username: username,
		Password: password,
	}
	if err := user.ValidateAndFill(); err != nil {
		switch {
		case errors.Is(err, model.ErrDatabase):
			common.SysLog(common.LogText("Bridge login database error for user %s: %v", username, err))
			c.JSON(http.StatusInternalServerError, gin.H{
				"success": false,
				"message": "Database error, please contact the administrator",
			})
		default:
			c.JSON(http.StatusUnauthorized, gin.H{
				"success": false,
				"message": "Username or password is incorrect, or user has been banned",
			})
		}
		return
	}

	// Enforce 2FA if enabled on the account.
	twoFA, err := model.GetTwoFAByUserId(user.Id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "Database error, please contact the administrator",
		})
		return
	}
	if twoFA != nil && twoFA.IsEnabled {
		if twoFA.IsLocked() {
			c.JSON(http.StatusTooManyRequests, gin.H{
				"success": false,
				"message": "Two-factor authentication is temporarily locked",
			})
			return
		}
		totpCode := strings.TrimSpace(req.TotpCode)
		if totpCode == "" {
			c.JSON(http.StatusOK, gin.H{
				"success": true,
				"data": gin.H{
					"require_2fa": true,
				},
			})
			return
		}
		valid, valErr := twoFA.ValidateTOTPAndUpdateUsage(totpCode)
		if valErr != nil || !valid {
			backupValid, backupErr := twoFA.ValidateBackupCodeAndUpdateUsage(totpCode)
			if backupErr != nil || !backupValid {
				_ = twoFA.IncrementFailedAttempts()
				c.JSON(http.StatusUnauthorized, gin.H{
					"success": false,
					"message": "Invalid two-factor authentication code",
				})
				return
			}
		}
		_ = twoFA.ResetFailedAttempts()
	}

	// Normalize scopes through the official PAT scope engine so user role rules apply.
	scopes, err := service.NormalizeAccessTokenScopes(user.Id, user.Role, setting.BridgeAllowedScopes)
	if err != nil || len(scopes) == 0 {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Account is not eligible for bridge scopes",
		})
		return
	}

	suffix, err := common.GenerateRandomCharsKey(43)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "Failed to generate bridge token",
		})
		return
	}

	now := common.GetTimestamp()
	expiresAt := now + int64(setting.BridgeTokenTTL.Seconds())
	rawToken := model.AccessTokenPrefix + suffix
	pat := &model.UserAccessToken{
		Name:      setting.BridgeTokenName,
		TokenHash: model.AccessTokenFingerprint(rawToken),
		TokenHint: model.AccessTokenHint(rawToken),
		ExpiresAt: expiresAt,
		CreatedAt: now,
	}
	if err := pat.SetScopes(scopes); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "Failed to encode bridge token scopes",
		})
		return
	}

	if err := model.ReplaceNamedUserAccessToken(user.Id, pat, service.AccessTokenMaxPerUser); err != nil {
		if errors.Is(err, model.ErrAccessTokenLimit) {
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": "Access token limit reached; please revoke an unused personal access token first",
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "Failed to persist bridge token",
		})
		return
	}

	c.Set("id", user.Id)
	c.Set("role", user.Role)
	c.Set("username", user.Username)
	recordUserSecurityAudit(c, user.Id, "bridge.login", map[string]any{
		"token_id":   pat.Id,
		"name":       pat.Name,
		"scopes":     scopes,
		"expires_at": pat.ExpiresAt,
		"token_ref":  pat.TokenHash,
	})

	general := operation_setting.GetGeneralSetting()
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"require_2fa":  false,
			"access_token": rawToken,
			"expires_at":   expiresAt,
			"scopes":       scopes,
			"user": gin.H{
				"id":                            user.Id,
				"username":                      user.Username,
				"display_name":                  user.DisplayName,
				"email":                         user.Email,
				"group":                         user.Group,
				"quota":                         user.Quota,
				"used_quota":                    user.UsedQuota,
				"quota_per_unit":                common.QuotaPerUnit,
				"display_in_currency":           operation_setting.IsCurrencyDisplay(),
				"quota_display_type":            operation_setting.GetQuotaDisplayType(),
				"custom_currency_symbol":        general.CustomCurrencySymbol,
				"custom_currency_exchange_rate": general.CustomCurrencyExchangeRate,
				"usd_exchange_rate":             operation_setting.USDExchangeRate,
			},
		},
	})
}
