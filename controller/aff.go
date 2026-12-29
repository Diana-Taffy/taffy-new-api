package controller

import (
	"errors"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/aff_setting"

	"github.com/gin-gonic/gin"
)

// maxAffPageSize bounds the page size of the invitation endpoints so a single
// request cannot ask for the whole ledger.
const maxAffPageSize = 100

// maskAffUsername hides the middle of an invitee username. The invitation page
// must not let an inviter enumerate or identify other accounts, so only a short
// prefix and suffix stay visible.
func maskAffUsername(username string) string {
	trimmed := strings.TrimSpace(username)
	if trimmed == "" {
		return ""
	}
	runes := []rune(trimmed)
	switch {
	case len(runes) <= 2:
		return strings.Repeat("*", len(runes))
	case len(runes) <= 4:
		return string(runes[:1]) + "***"
	default:
		return string(runes[:2]) + "***" + string(runes[len(runes)-2:])
	}
}

// ensureAffCode returns the user's invitation code, creating one when the
// account predates the invitation feature.
func ensureAffCode(user *model.User) (string, error) {
	if user.AffCode != "" {
		return user.AffCode, nil
	}
	user.AffCode = common.GetRandomString(4)
	if err := user.Update(false); err != nil {
		return "", err
	}
	return user.AffCode, nil
}

// affPageQuery reads the pagination of the invitation endpoints. It accepts the
// documented page/page_size pair in addition to the shared p/page_size form.
func affPageQuery(c *gin.Context) *common.PageInfo {
	pageInfo := common.GetPageQuery(c)
	if c.Query("p") == "" {
		if page, err := strconv.Atoi(c.Query("page")); err == nil && page > 0 {
			pageInfo.Page = page
		}
	}
	if pageInfo.Page < 1 {
		pageInfo.Page = 1
	}
	if pageInfo.PageSize < 1 {
		pageInfo.PageSize = common.ItemsPerPage
	}
	if pageInfo.PageSize > maxAffPageSize {
		pageInfo.PageSize = maxAffPageSize
	}
	return pageInfo
}

// AffSummaryResponse is the dashboard summary of the invitation page.
type AffSummaryResponse struct {
	AffCode string `json:"aff_code"`
	// InvitePath is the console path an invitation link appends the code to.
	InvitePath string `json:"invite_path"`
	// RebateEnabled reports whether new rebates are currently accruing.
	RebateEnabled bool `json:"rebate_enabled"`
	RebateRatio   int  `json:"rebate_ratio"`
	FreezeDays    int  `json:"freeze_days"`
	// InvitedCount is the number of users who registered with this code.
	InvitedCount int64 `json:"invited_count"`
	// RebateInviteeCount is how many of them produced at least one rebate.
	RebateInviteeCount int64 `json:"rebate_invitee_count"`
	// FrozenQuota is earned but still inside the freeze window.
	FrozenQuota int64 `json:"frozen_quota"`
	// AvailableQuota is the withdrawable reward balance. A withdrawal debits
	// aff_quota when it is applied, so this value already excludes requests in
	// flight and must not be reduced again by the client.
	AvailableQuota int64 `json:"available_quota"`
	// WithdrawingQuota is the total of requests awaiting review or payout.
	WithdrawingQuota int64 `json:"withdrawing_quota"`
	// TotalRebateQuota is the lifetime credited amount.
	TotalRebateQuota int64    `json:"total_rebate_quota"`
	MinWithdrawQuota int      `json:"min_withdraw_quota"`
	WithdrawMethods  []string `json:"withdraw_methods"`
	// RequirePaidInvitee explains why a fresh invitee has produced no rebate yet.
	RequirePaidInvitee bool `json:"require_paid_invitee"`
	// PayoutCoolingHours is how long a freshly changed payout account stays
	// locked. Zero means the cooling-down period is disabled.
	PayoutCoolingHours int `json:"payout_cooling_hours"`
}

// GetAffSummary returns the invitation summary of the current user.
func GetAffSummary(c *gin.Context) {
	userId := c.GetInt("id")
	user, err := model.GetUserById(userId, true)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	affCode, err := ensureAffCode(user)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	invitedCount, err := model.CountAffInvitees(userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	rebateInviteeCount, err := model.CountAffInviteesWithRebate(userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	frozenQuota, err := model.SumAffRebateQuota(userId, "rebate_quota", []string{model.AffRebateStatusFrozen})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	frozenReversed, err := model.SumAffRebateQuota(userId, "reversed_quota", []string{model.AffRebateStatusFrozen})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	withdrawingQuota, err := model.SumAffWithdrawalInFlight(userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, AffSummaryResponse{
		AffCode:            affCode,
		InvitePath:         "/register?aff=" + affCode,
		RebateEnabled:      aff_setting.RebateEnabled(),
		RebateRatio:        aff_setting.RebateRatio(),
		FreezeDays:         aff_setting.RebateFreezeDays(),
		InvitedCount:       invitedCount,
		RebateInviteeCount: rebateInviteeCount,
		FrozenQuota:        max(frozenQuota-frozenReversed, 0),
		AvailableQuota:     int64(user.AffQuota),
		WithdrawingQuota:   withdrawingQuota,
		TotalRebateQuota:   int64(user.AffHistoryQuota),
		MinWithdrawQuota:   aff_setting.WithdrawMinQuota(),
		WithdrawMethods:    aff_setting.WithdrawMethods(),
		RequirePaidInvitee: aff_setting.RequirePaidInvitee(),
		PayoutCoolingHours: aff_setting.PayoutCoolingHours(),
	})
}

// AffInviteeResponse is one masked invitee row.
type AffInviteeResponse struct {
	InviteeId int    `json:"invitee_id"`
	Username  string `json:"username"`
	CreatedAt int64  `json:"created_at"`
	// RebateQuota is the net rebate this invitee has produced.
	RebateQuota int64 `json:"rebate_quota"`
	FrozenQuota int64 `json:"frozen_quota"`
}

// GetAffInvitees returns the current user's invitees, paged.
func GetAffInvitees(c *gin.Context) {
	userId := c.GetInt("id")
	pageInfo := affPageQuery(c)
	invitees, total, err := model.ListAffInvitees(userId, pageInfo.PageSize, pageInfo.GetStartIdx())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	items := make([]AffInviteeResponse, 0, len(invitees))
	for _, invitee := range invitees {
		items = append(items, AffInviteeResponse{
			InviteeId:   invitee.InviteeId,
			Username:    maskAffUsername(invitee.Username),
			CreatedAt:   invitee.CreatedAt,
			RebateQuota: invitee.RebateQuota,
			FrozenQuota: invitee.FrozenQuota,
		})
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(items)
	common.ApiSuccess(c, pageInfo)
}

// AffRebateResponse is one rebate ledger row.
type AffRebateResponse struct {
	Id            int    `json:"id"`
	InviteeId     int    `json:"invitee_id"`
	Invitee       string `json:"invitee"`
	ConsumeQuota  int64  `json:"consume_quota"`
	Ratio         int    `json:"ratio"`
	RebateQuota   int    `json:"rebate_quota"`
	ReversedQuota int    `json:"reversed_quota"`
	Status        string `json:"status"`
	AvailableAt   int64  `json:"available_at"`
	CreatedAt     int64  `json:"created_at"`
}

// GetAffRebates returns the current user's rebate ledger, paged.
func GetAffRebates(c *gin.Context) {
	userId := c.GetInt("id")
	pageInfo := affPageQuery(c)
	filter := model.AffRebateRecordFilter{InviterId: userId, Status: strings.TrimSpace(c.Query("status"))}
	records, total, err := model.ListAffRebateRecords(filter, pageInfo.PageSize, pageInfo.GetStartIdx())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	items := make([]AffRebateResponse, 0, len(records))
	for _, record := range records {
		items = append(items, AffRebateResponse{
			Id:            record.Id,
			InviteeId:     record.InviteeId,
			Invitee:       maskAffUsername(affUsernameForDisplay(record.InviteeId)),
			ConsumeQuota:  record.ConsumeQuota,
			Ratio:         record.Ratio,
			RebateQuota:   record.RebateQuota,
			ReversedQuota: record.ReversedQuota,
			Status:        record.Status,
			AvailableAt:   record.AvailableAt,
			CreatedAt:     record.CreatedAt,
		})
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(items)
	common.ApiSuccess(c, pageInfo)
}

// affUsernameForDisplay resolves an invitee username for masking. A missing row
// degrades to an empty label instead of failing the whole page.
func affUsernameForDisplay(userId int) string {
	username, err := model.GetUsernameById(userId, false)
	if err != nil {
		return ""
	}
	return username
}

// AffPayoutAccountResponse exposes the stored payout account. Payment codes are
// the user's own data and are returned as-is so the console can re-render them.
type AffPayoutAccountResponse struct {
	AlipayQrContent string `json:"alipay_qr_content"`
	AlipayName      string `json:"alipay_name"`
	WechatQrContent string `json:"wechat_qr_content"`
	WechatName      string `json:"wechat_name"`
	UpdatedAt       int64  `json:"updated_at"`
	// CoolingDownSeconds is the remaining wait before a withdrawal may use a
	// freshly changed account.
	CoolingDownSeconds int64 `json:"cooling_down_seconds"`
}

// GetAffPayoutAccount returns the current user's payout account.
func GetAffPayoutAccount(c *gin.Context) {
	userId := c.GetInt("id")
	account, err := model.GetAffPayoutAccount(userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	response := AffPayoutAccountResponse{}
	if account != nil {
		response.AlipayQrContent = account.AlipayQrContent
		response.AlipayName = account.AlipayName
		response.WechatQrContent = account.WechatQrContent
		response.WechatName = account.WechatName
		response.UpdatedAt = account.UpdatedAt
		response.CoolingDownSeconds = affPayoutCoolingDownRemaining(account.UpdatedAt, common.GetTimestamp())
	}
	common.ApiSuccess(c, response)
}

// affPayoutCoolingDownRemaining reports the seconds left in the cooling-down
// period of a payout account.
func affPayoutCoolingDownRemaining(updatedAt int64, now int64) int64 {
	if updatedAt <= 0 {
		return 0
	}
	coolingDown := aff_setting.PayoutCoolingSeconds()
	if coolingDown <= 0 {
		return 0
	}
	return max(updatedAt+coolingDown-now, 0)
}

// AffPayoutAccountRequest is the payout account update payload.
type AffPayoutAccountRequest struct {
	AlipayQrContent string `json:"alipay_qr_content"`
	AlipayName      string `json:"alipay_name"`
	WechatQrContent string `json:"wechat_qr_content"`
	WechatName      string `json:"wechat_name"`
}

// UpdateAffPayoutAccount stores a payout account after a step-up verification.
// Redirecting a payout is as sensitive as changing a credential, so the request
// must carry a security proof for the payout scope.
func UpdateAffPayoutAccount(c *gin.Context) {
	userId := c.GetInt("id")
	var request AffPayoutAccountRequest
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	// The proof is consumed before the write: a failed validation must not leave
	// a reusable verification behind.
	authorization := middleware.RequireSecurityProof(c, service.VerificationOperation{Scope: service.VerificationScopeAffPayoutAccount})
	if authorization == nil {
		return
	}
	account, err := model.SaveAffPayoutAccount(userId, request.AlipayQrContent, request.AlipayName, request.WechatQrContent, request.WechatName)
	if err != nil {
		recordUserSecurityAudit(c, userId, "user.aff_payout_account.update", map[string]any{"success": false})
		common.ApiError(c, err)
		return
	}
	recordUserSecurityAudit(c, userId, "user.aff_payout_account.update", map[string]any{
		"success":          true,
		"has_alipay":       account.AlipayQrContent != "",
		"has_wechat":       account.WechatQrContent != "",
		"proof_method":     authorization.Method,
		"cooling_down_sec": affPayoutCoolingDownRemaining(account.UpdatedAt, common.GetTimestamp()),
	})
	common.ApiSuccess(c, AffPayoutAccountResponse{
		AlipayQrContent:    account.AlipayQrContent,
		AlipayName:         account.AlipayName,
		WechatQrContent:    account.WechatQrContent,
		WechatName:         account.WechatName,
		UpdatedAt:          account.UpdatedAt,
		CoolingDownSeconds: affPayoutCoolingDownRemaining(account.UpdatedAt, common.GetTimestamp()),
	})
}

// AffWithdrawalRequest is the withdrawal application payload.
type AffWithdrawalRequest struct {
	Method string `json:"method"`
	Quota  int    `json:"quota"`
}

// CreateAffWithdrawal applies for a withdrawal of the invitation reward.
func CreateAffWithdrawal(c *gin.Context) {
	if !requirePaymentCompliance(c) {
		return
	}
	userId := c.GetInt("id")
	var request AffWithdrawalRequest
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	withdrawal, err := model.CreateAffWithdrawal(model.AffWithdrawalRequest{
		UserId: userId,
		Method: strings.TrimSpace(request.Method),
		Quota:  request.Quota,
	})
	if err != nil {
		var message *common.Message
		if errors.As(err, &message) {
			common.ApiError(c, err)
			return
		}
		common.ApiErrorT(c, "Withdrawal application failed: {{error}}", map[string]any{"error": err.Error()})
		return
	}
	recordUserSecurityAudit(c, userId, "user.aff_withdrawal.create", map[string]any{
		"withdrawal_id": withdrawal.Id,
		"method":        withdrawal.Method,
		"quota":         withdrawal.Quota,
	})
	common.ApiSuccess(c, withdrawal)
}

// AffWithdrawalResponse is the user-facing withdrawal row.
type AffWithdrawalResponse struct {
	Id             int     `json:"id"`
	Quota          int     `json:"quota"`
	AmountSnapshot float64 `json:"amount_snapshot"`
	Method         string  `json:"method"`
	Status         string  `json:"status"`
	AdminRemark    string  `json:"admin_remark"`
	CreatedAt      int64   `json:"created_at"`
	ReviewedAt     int64   `json:"reviewed_at"`
	PaidAt         int64   `json:"paid_at"`
}

// GetAffWithdrawals returns the current user's withdrawal requests, paged.
func GetAffWithdrawals(c *gin.Context) {
	userId := c.GetInt("id")
	pageInfo := affPageQuery(c)
	filter := model.AffWithdrawalFilter{UserId: userId, Status: strings.TrimSpace(c.Query("status"))}
	withdrawals, total, err := model.ListAffWithdrawals(filter, pageInfo.PageSize, pageInfo.GetStartIdx())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	items := make([]AffWithdrawalResponse, 0, len(withdrawals))
	for _, withdrawal := range withdrawals {
		items = append(items, AffWithdrawalResponse{
			Id:             withdrawal.Id,
			Quota:          withdrawal.Quota,
			AmountSnapshot: withdrawal.AmountSnapshot,
			Method:         withdrawal.Method,
			Status:         withdrawal.Status,
			AdminRemark:    withdrawal.AdminRemark,
			CreatedAt:      withdrawal.CreatedAt,
			ReviewedAt:     withdrawal.ReviewedAt,
			PaidAt:         withdrawal.PaidAt,
		})
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(items)
	common.ApiSuccess(c, pageInfo)
}
