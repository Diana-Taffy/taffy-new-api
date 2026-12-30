package controller

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupBridgeAuthTestDB(t *testing.T) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.UserAccessToken{}, &model.TwoFA{}, &model.TwoFABackupCode{}, &model.AuditLog{}, &model.Log{}, &model.Option{}))
	oldDB := model.DB
	oldLogDB := model.LOG_DB
	oldRedis := common.RedisEnabled
	model.DB = db
	model.LOG_DB = db
	common.RedisEnabled = false
	t.Cleanup(func() {
		model.DB = oldDB
		model.LOG_DB = oldLogDB
		common.RedisEnabled = oldRedis
	})
}

func TestBridgeLoginSecurityAndScopeIssuance(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupBridgeAuthTestDB(t)

	common.OptionMapRWMutex.Lock()
	oldPwdEnabled := common.PasswordLoginEnabled
	common.PasswordLoginEnabled = true
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		common.PasswordLoginEnabled = oldPwdEnabled
		common.OptionMapRWMutex.Unlock()
	})

	hashed, err := common.Password2Hash("SuperSecretPass123!")
	require.NoError(t, err)
	user := model.User{
		Username:    "alice",
		DisplayName: "Alice",
		Email:       "alice@example.com",
		Password:    hashed,
		Role:        common.RoleCommonUser,
		Status:      common.UserStatusEnabled,
		Quota:       500000,
		Group:       "default",
	}
	require.NoError(t, model.DB.Create(&user).Error)

	r := gin.New()
	r.POST("/api/bridge/auth/login", BridgeLogin)

	// 1. Fail-closed when BRIDGE_AUTH_SECRET is unset
	t.Setenv("BRIDGE_AUTH_SECRET", "")
	body := []byte(`{"username":"alice","password":"SuperSecretPass123!"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/bridge/auth/login", bytes.NewReader(body))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusServiceUnavailable, w.Code)

	// 2. Reject invalid HMAC signature
	secret := "test-bridge-secret-32-bytes-minimum"
	t.Setenv("BRIDGE_AUTH_SECRET", secret)
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	req = httptest.NewRequest(http.MethodPost, "/api/bridge/auth/login", bytes.NewReader(body))
	req.Header.Set(bridgeTimestampHeader, ts)
	req.Header.Set(bridgeSignatureHeader, "deadbeef")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusUnauthorized, w.Code)

	// 3. Reject stale timestamp (replay guard)
	staleTs := strconv.FormatInt(time.Now().Add(-5*time.Minute).Unix(), 10)
	req = httptest.NewRequest(http.MethodPost, "/api/bridge/auth/login", bytes.NewReader(body))
	req.Header.Set(bridgeTimestampHeader, staleTs)
	req.Header.Set(bridgeSignatureHeader, ComputeBridgeSignature(secret, staleTs, body))
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusUnauthorized, w.Code)

	// 4. Valid login returns least-privilege PAT & rotates on repeat login
	var firstToken string
	for i := 0; i < 2; i++ {
		nowTs := strconv.FormatInt(time.Now().Unix(), 10)
		req = httptest.NewRequest(http.MethodPost, "/api/bridge/auth/login", bytes.NewReader(body))
		req.Header.Set(bridgeTimestampHeader, nowTs)
		req.Header.Set(bridgeSignatureHeader, ComputeBridgeSignature(secret, nowTs, body))
		w = httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())

		var resp struct {
			Success bool `json:"success"`
			Data    struct {
				Require2FA  bool     `json:"require_2fa"`
				AccessToken string   `json:"access_token"`
				Scopes      []string `json:"scopes"`
				User        struct {
					ID       int    `json:"id"`
					Username string `json:"username"`
					Quota    int    `json:"quota"`
				} `json:"user"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		require.True(t, resp.Success)
		require.False(t, resp.Data.Require2FA)
		require.True(t, len(resp.Data.AccessToken) > 20)
		require.Equal(t, user.Id, resp.Data.User.ID)
		require.Equal(t, "alice", resp.Data.User.Username)
		require.NotContains(t, resp.Data.Scopes, "account_security:write")
		require.NotContains(t, resp.Data.Scopes, "profile:write")
		require.Contains(t, resp.Data.Scopes, "api_key:read")
		if i == 0 {
			firstToken = resp.Data.AccessToken
		} else {
			require.NotEqual(t, firstToken, resp.Data.AccessToken)
		}
	}

	// Only 1 bridge PAT row should exist after rotation
	tokens, err := model.ListUserAccessTokens(user.Id)
	require.NoError(t, err)
	require.Len(t, tokens, 1)
	require.Equal(t, setting.BridgeTokenName, tokens[0].Name)
}
