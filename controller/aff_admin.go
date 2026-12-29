package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

// affAdminWithdrawalResponse is one withdrawal row of the review console. The
// payout snapshot is included because the administrator needs the payment code
// to pay out, while audit logs never receive it.
type affAdminWithdrawalResponse struct {
	Id             int     `json:"id"`
	UserId         int     `json:"user_id"`
	Username       string  `json:"username"`
	Quota          int     `json:"quota"`
	AmountSnapshot float64 `json:"amount_snapshot"`
	Method         string  `json:"method"`
	PayoutSnapshot string  `json:"payout_snapshot"`
	Status         string  `json:"status"`
	AdminId        int     `json:"admin_id"`
	AdminRemark    string  `json:"admin_remark"`
	CreatedAt      int64   `json:"created_at"`
	ReviewedAt     int64   `json:"reviewed_at"`
	PaidAt         int64   `json:"paid_at"`
}

// AdminListAffWithdrawals returns withdrawal requests for manual review.
func AdminListAffWithdrawals(c *gin.Context) {
	pageInfo := affPageQuery(c)
	filter := model.AffWithdrawalFilter{Status: strings.TrimSpace(c.Query("status"))}
	if userId, err := strconv.Atoi(strings.TrimSpace(c.Query("user_id"))); err == nil && userId > 0 {
		filter.UserId = userId
	}
	withdrawals, total, err := model.ListAffWithdrawals(filter, pageInfo.PageSize, pageInfo.GetStartIdx())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	items := make([]affAdminWithdrawalResponse, 0, len(withdrawals))
	for _, withdrawal := range withdrawals {
		items = append(items, affAdminWithdrawalResponse{
			Id:             withdrawal.Id,
			UserId:         withdrawal.UserId,
			Username:       withdrawal.Username,
			Quota:          withdrawal.Quota,
			AmountSnapshot: withdrawal.AmountSnapshot,
			Method:         withdrawal.Method,
			PayoutSnapshot: withdrawal.PayoutSnapshot,
			Status:         withdrawal.Status,
			AdminId:        withdrawal.AdminId,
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

// affWithdrawalIdParam reads the withdrawal id of a review action.
func affWithdrawalIdParam(c *gin.Context) (int, bool) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return 0, false
	}
	return id, true
}

// AdminApproveAffWithdrawal approves a pending withdrawal. A balance withdrawal
// is converted into site quota in the same transaction and ends as paid, because
// an internal conversion is not a payout.
func AdminApproveAffWithdrawal(c *gin.Context) {
	withdrawalId, ok := affWithdrawalIdParam(c)
	if !ok {
		return
	}
	adminId := c.GetInt("id")
	withdrawal, err := model.ApproveAffWithdrawal(withdrawalId, adminId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "aff.withdrawal.approve", map[string]any{
		"withdrawal_id":  withdrawal.Id,
		"target_user_id": withdrawal.UserId,
		"quota":          withdrawal.Quota,
		"method":         withdrawal.Method,
		"status":         withdrawal.Status,
	})
	common.ApiSuccess(c, withdrawal)
}

// affWithdrawalRemarkRequest carries the mandatory administrator remark.
type affWithdrawalRemarkRequest struct {
	AdminRemark string `json:"admin_remark"`
}

// AdminMarkAffWithdrawalPaid records the manual payout of an approved external
// withdrawal.
func AdminMarkAffWithdrawalPaid(c *gin.Context) {
	withdrawalId, ok := affWithdrawalIdParam(c)
	if !ok {
		return
	}
	var request affWithdrawalRemarkRequest
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	adminId := c.GetInt("id")
	withdrawal, err := model.MarkAffWithdrawalPaid(withdrawalId, adminId, request.AdminRemark)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "aff.withdrawal.paid", map[string]any{
		"withdrawal_id":  withdrawal.Id,
		"target_user_id": withdrawal.UserId,
		"quota":          withdrawal.Quota,
		"method":         withdrawal.Method,
		"remark":         withdrawal.AdminRemark,
	})
	common.ApiSuccess(c, withdrawal)
}

// AdminRejectAffWithdrawal rejects a request and refunds the reward balance.
func AdminRejectAffWithdrawal(c *gin.Context) {
	withdrawalId, ok := affWithdrawalIdParam(c)
	if !ok {
		return
	}
	var request affWithdrawalRemarkRequest
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	adminId := c.GetInt("id")
	withdrawal, err := model.RejectAffWithdrawal(withdrawalId, adminId, request.AdminRemark)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "aff.withdrawal.reject", map[string]any{
		"withdrawal_id":  withdrawal.Id,
		"target_user_id": withdrawal.UserId,
		"quota":          withdrawal.Quota,
		"method":         withdrawal.Method,
		"remark":         withdrawal.AdminRemark,
	})
	common.ApiSuccess(c, withdrawal)
}

// AdminDeleteAffWithdrawal removes a reviewed withdrawal from the console.
//
// The row is soft-deleted so the audit trail survives, and no balance moves: a
// settled amount is never refunded by deleting its record.
func AdminDeleteAffWithdrawal(c *gin.Context) {
	withdrawalId, ok := affWithdrawalIdParam(c)
	if !ok {
		return
	}
	adminId := c.GetInt("id")
	withdrawal, err := model.DeleteAffWithdrawal(withdrawalId, adminId)
	if err != nil {
		status := http.StatusInternalServerError
		switch {
		case errors.Is(err, model.ErrAffWithdrawalInvalidRequest):
			status = http.StatusBadRequest
		case errors.Is(err, model.ErrAffWithdrawalNotFound):
			status = http.StatusNotFound
		case errors.Is(err, model.ErrAffWithdrawalNotDeletable), errors.Is(err, model.ErrAffWithdrawalStateConflict):
			status = http.StatusConflict
		}
		common.ApiErrorStatus(c, status, err)
		return
	}
	// The payout snapshot never reaches the audit log: it carries the payment code.
	recordManageAudit(c, "aff.withdrawal.delete", map[string]any{
		"withdrawal_id": withdrawal.Id,
		"status":        withdrawal.Status,
		"quota":         withdrawal.Quota,
		"user_id":       withdrawal.UserId,
	})
	common.ApiSuccess(c, gin.H{"id": withdrawal.Id})
}

// affAdminRebateResponse is one rebate ledger row with full identifiers.
type affAdminRebateResponse struct {
	Id            int    `json:"id"`
	InviterId     int    `json:"inviter_id"`
	InviterName   string `json:"inviter_name"`
	InviteeId     int    `json:"invitee_id"`
	InviteeName   string `json:"invitee_name"`
	ConsumeQuota  int64  `json:"consume_quota"`
	Ratio         int    `json:"ratio"`
	RebateQuota   int    `json:"rebate_quota"`
	ReversedQuota int    `json:"reversed_quota"`
	Status        string `json:"status"`
	AvailableAt   int64  `json:"available_at"`
	CreatedAt     int64  `json:"created_at"`
}

// AdminListAffRebates returns the site-wide rebate ledger, filterable by inviter,
// invitee and status.
func AdminListAffRebates(c *gin.Context) {
	pageInfo := affPageQuery(c)
	filter := model.AffRebateRecordFilter{Status: strings.TrimSpace(c.Query("status"))}
	if inviterId, err := strconv.Atoi(strings.TrimSpace(c.Query("inviter_id"))); err == nil && inviterId > 0 {
		filter.InviterId = inviterId
	}
	if inviteeId, err := strconv.Atoi(strings.TrimSpace(c.Query("invitee_id"))); err == nil && inviteeId > 0 {
		filter.InviteeId = inviteeId
	}
	records, total, err := model.ListAffRebateRecords(filter, pageInfo.PageSize, pageInfo.GetStartIdx())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	items := make([]affAdminRebateResponse, 0, len(records))
	for _, record := range records {
		items = append(items, affAdminRebateResponse{
			Id:            record.Id,
			InviterId:     record.InviterId,
			InviterName:   affUsernameForDisplay(record.InviterId),
			InviteeId:     record.InviteeId,
			InviteeName:   affUsernameForDisplay(record.InviteeId),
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
