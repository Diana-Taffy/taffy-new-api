package model

import (
	"errors"
	"regexp"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/aff_setting"

	"gorm.io/gorm"
)

// Withdrawal states. The flow is strictly one-way:
// pending -> approved -> paid, and pending|approved -> rejected.
const (
	AffWithdrawalStatusPending  = "pending"
	AffWithdrawalStatusApproved = "approved"
	AffWithdrawalStatusPaid     = "paid"
	AffWithdrawalStatusRejected = "rejected"
)

// Payout account constraints. Only the decoded payment-code text is stored, so
// no uploaded file ever reaches the server and no shared disk is required.
const (
	affPayoutContentMaxLength  = 512
	affPayoutNameMaxLength     = 64
	affPayoutSnapshotMaxLength = 768
)

// Payment code prefixes accepted for each external method.
var (
	affAlipayPrefixes  = []string{"https://qr.alipay.com/"}
	affWechatPrefixes  = []string{"wxp://", "https://qr.weixin.qq.com/"}
	affPayoutContentRe = regexp.MustCompile(`^[\x21-\x7e]+$`)
)

// User-facing withdrawal errors. They are message keys: the web console
// translates the English text.
var (
	ErrAffWithdrawalInProgress        error = common.NewMessage("You already have a withdrawal request in progress.")
	ErrAffWithdrawalQuotaInsufficient error = common.NewMessage("Invitation reward balance is not enough for this withdrawal.")
	ErrAffWithdrawalBelowMinimum      error = common.NewMessage("The withdrawal amount is below the minimum.")
	ErrAffWithdrawalMethodUnavailable error = common.NewMessage("This withdrawal method is currently unavailable.")
	ErrAffPayoutAccountMissing        error = common.NewMessage("Add a payout account before using this withdrawal method.")
	ErrAffWithdrawalStateConflict     error = common.NewMessage("This withdrawal has already been processed.")
	ErrAffWithdrawalNotDeletable      error = common.NewMessage("Only paid or rejected withdrawals can be deleted")
	ErrAffWithdrawalNotFound          error = common.NewMessage("Withdrawal not found.")
	ErrAffWithdrawalRemarkRequired    error = common.NewMessage("An admin remark is required for this action.")
	ErrAffWithdrawalInvalidRequest    error = common.NewMessage("Invalid parameters")
	ErrAffWithdrawalSelfApproval      error = common.NewMessage("Administrators cannot approve or mark paid their own withdrawal requests.")
	ErrAffPayoutAccountInvalid        error = common.NewMessage("The payout account details are invalid.")
)

// AffPayoutAccount stores decoded payment-code text for a user. One row per
// user; the unique index keeps the upsert idempotent.
type AffPayoutAccount struct {
	Id              int    `json:"id"`
	UserId          int    `json:"user_id" gorm:"uniqueIndex"`
	AlipayQrContent string `json:"alipay_qr_content" gorm:"type:varchar(512)"`
	AlipayName      string `json:"alipay_name" gorm:"type:varchar(64)"`
	WechatQrContent string `json:"wechat_qr_content" gorm:"type:varchar(512)"`
	WechatName      string `json:"wechat_name" gorm:"type:varchar(64)"`
	CreatedAt       int64  `json:"created_at"`
	UpdatedAt       int64  `json:"updated_at"`
}

// TableName pins the payout account table name.
func (AffPayoutAccount) TableName() string {
	return "aff_payout_accounts"
}

// AffWithdrawal is one manual-review payout request. Quota is debited from
// aff_quota when the request is created, so an approved request can never
// overdraw the inviter's reward balance.
type AffWithdrawal struct {
	Id     int `json:"id"`
	UserId int `json:"user_id" gorm:"index"`
	// Username is populated by list queries for the review console.
	Username string `json:"username,omitempty" gorm:"-:all"`
	Quota    int    `json:"quota" gorm:"type:int;not null;default:0"`
	// AmountSnapshot is the display-only fiat amount at request time.
	AmountSnapshot float64 `json:"amount_snapshot"`
	Method         string  `json:"method" gorm:"type:varchar(16);not null"`
	// PayoutSnapshot freezes the payout code text and the account name so later
	// account edits cannot change an in-flight request.
	PayoutSnapshot string `json:"payout_snapshot" gorm:"type:text"`
	Status         string `json:"status" gorm:"type:varchar(16);not null;default:'pending';index:idx_aff_withdrawal_status_time,priority:1"`
	AdminId        int    `json:"admin_id" gorm:"type:int;not null;default:0"`
	AdminRemark    string `json:"admin_remark" gorm:"type:varchar(255)"`
	CreatedAt      int64  `json:"created_at" gorm:"index:idx_aff_withdrawal_status_time,priority:2"`
	ReviewedAt     int64  `json:"reviewed_at"`
	PaidAt         int64  `json:"paid_at"`
	// DeletedAt keeps a removed request in the table for auditing while the
	// review console stops listing it.
	DeletedAt gorm.DeletedAt `json:"-" gorm:"index"`
}

// TableName pins the withdrawal table name.
func (AffWithdrawal) TableName() string {
	return "aff_withdrawals"
}

// AffWithdrawalFilter narrows a withdrawal list query.
type AffWithdrawalFilter struct {
	UserId int
	Status string
}

// GetAffPayoutAccount returns the user's payout account, or nil when unset.
func GetAffPayoutAccount(userId int) (*AffPayoutAccount, error) {
	var account AffPayoutAccount
	err := DB.Where("user_id = ?", userId).First(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &account, nil
}

// ValidateAffPayoutContent checks the decoded payment-code text of one method.
func ValidateAffPayoutContent(method string, content string) error {
	content = strings.TrimSpace(content)
	if content == "" || len(content) > affPayoutContentMaxLength || !affPayoutContentRe.MatchString(content) {
		return ErrAffPayoutAccountInvalid
	}
	var prefixes []string
	switch method {
	case aff_setting.WithdrawMethodAlipay:
		prefixes = affAlipayPrefixes
	case aff_setting.WithdrawMethodWechat:
		prefixes = affWechatPrefixes
	default:
		return ErrAffPayoutAccountInvalid
	}
	for _, prefix := range prefixes {
		if strings.HasPrefix(content, prefix) && len(content) > len(prefix) {
			return nil
		}
	}
	return ErrAffPayoutAccountInvalid
}

// ValidateAffPayoutName checks the real-name field of one method.
func ValidateAffPayoutName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > affPayoutNameMaxLength {
		return ErrAffPayoutAccountInvalid
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return ErrAffPayoutAccountInvalid
		}
	}
	return nil
}

// SaveAffPayoutAccount validates and stores the user's payout account. Every
// save refreshes UpdatedAt, which starts the withdrawal cooling-down period
// period.
func SaveAffPayoutAccount(userId int, alipayQrContent string, alipayName string, wechatQrContent string, wechatName string) (*AffPayoutAccount, error) {
	alipayQrContent = strings.TrimSpace(alipayQrContent)
	alipayName = strings.TrimSpace(alipayName)
	wechatQrContent = strings.TrimSpace(wechatQrContent)
	wechatName = strings.TrimSpace(wechatName)
	if alipayQrContent == "" {
		alipayName = ""
	} else {
		if err := ValidateAffPayoutContent(aff_setting.WithdrawMethodAlipay, alipayQrContent); err != nil {
			return nil, err
		}
		if err := ValidateAffPayoutName(alipayName); err != nil {
			return nil, err
		}
	}
	if wechatQrContent == "" {
		wechatName = ""
	} else {
		if err := ValidateAffPayoutContent(aff_setting.WithdrawMethodWechat, wechatQrContent); err != nil {
			return nil, err
		}
		if err := ValidateAffPayoutName(wechatName); err != nil {
			return nil, err
		}
	}
	now := common.GetTimestamp()
	var saved AffPayoutAccount
	err := DB.Transaction(func(tx *gorm.DB) error {
		err := lockForUpdate(tx).Where("user_id = ?", userId).First(&saved).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			saved = AffPayoutAccount{UserId: userId, CreatedAt: now}
			saved.AlipayQrContent = alipayQrContent
			saved.AlipayName = alipayName
			saved.WechatQrContent = wechatQrContent
			saved.WechatName = wechatName
			saved.UpdatedAt = now
			return tx.Create(&saved).Error
		}
		if err != nil {
			return err
		}
		result := tx.Model(&AffPayoutAccount{}).
			Where("id = ?", saved.Id).
			Updates(map[string]any{
				"alipay_qr_content": alipayQrContent,
				"alipay_name":       alipayName,
				"wechat_qr_content": wechatQrContent,
				"wechat_name":       wechatName,
				"updated_at":        now,
			})
		if result.Error != nil {
			return result.Error
		}
		return tx.Where("id = ?", saved.Id).First(&saved).Error
	})
	if err != nil {
		return nil, err
	}
	return &saved, nil
}

// AffWithdrawalRequest is the validated input of a withdrawal application.
type AffWithdrawalRequest struct {
	UserId int
	Method string
	Quota  int
}

// CreateAffWithdrawal debits the reward balance and records a pending request.
// The user row is locked so concurrent requests cannot overdraw aff_quota or
// create two requests in flight.
func CreateAffWithdrawal(request AffWithdrawalRequest) (*AffWithdrawal, error) {
	if request.UserId <= 0 || request.Quota <= 0 {
		return nil, ErrAffWithdrawalInvalidRequest
	}
	if !aff_setting.WithdrawMethodEnabled(request.Method) {
		return nil, ErrAffWithdrawalMethodUnavailable
	}
	if request.Quota < aff_setting.WithdrawMinQuota() {
		return nil, ErrAffWithdrawalBelowMinimum
	}
	now := common.GetTimestamp()
	var withdrawal AffWithdrawal
	err := DB.Transaction(func(tx *gorm.DB) error {
		var user User
		err := lockForUpdate(tx).Select("id", "aff_quota").Where("id = ?", request.UserId).First(&user).Error
		if err != nil {
			return err
		}
		// One request in flight per user, checked before the balance so the user
		// gets the accurate reason. The user row lock above serialises this check,
		// and the debit below re-checks the balance, so a concurrent second request
		// cannot pass both guards.
		var inFlight int64
		if err := tx.Model(&AffWithdrawal{}).
			Where("user_id = ? AND status IN ?", request.UserId, []string{AffWithdrawalStatusPending, AffWithdrawalStatusApproved}).
			Count(&inFlight).Error; err != nil {
			return err
		}
		if inFlight > 0 {
			return ErrAffWithdrawalInProgress
		}
		if user.AffQuota < request.Quota {
			return ErrAffWithdrawalQuotaInsufficient
		}
		payoutSnapshot := ""
		if request.Method != aff_setting.WithdrawMethodBalance {
			account, err := affPayoutAccountForMethod(tx, request.UserId, request.Method, now)
			if err != nil {
				return err
			}
			payoutSnapshot = affPayoutSnapshot(request.Method, account)
		}
		result := tx.Model(&User{}).
			Where("id = ? AND aff_quota >= ?", request.UserId, request.Quota).
			Update("aff_quota", gorm.Expr("aff_quota - ?", request.Quota))
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrAffWithdrawalQuotaInsufficient
		}
		withdrawal = AffWithdrawal{
			UserId:         request.UserId,
			Quota:          request.Quota,
			AmountSnapshot: quotaToAmount(request.Quota),
			Method:         request.Method,
			PayoutSnapshot: payoutSnapshot,
			Status:         AffWithdrawalStatusPending,
			CreatedAt:      now,
		}
		return tx.Create(&withdrawal).Error
	})
	if err != nil {
		return nil, err
	}
	return &withdrawal, nil
}

// CoolingDownMessageKey is the message template of a payout account that was
// changed too recently. The console translates it and fills in the configured
// window, so disabling the cooling-down period never leaves a stale "24 hours".
const CoolingDownMessageKey = "The payout account was changed in the last {{hours}} hours. Try again later."

// affPayoutAccountCoolingDownError builds the cooling-down error for the window
// currently configured by AffPayoutCoolingHours.
func affPayoutAccountCoolingDownError() error {
	return common.NewMessage(CoolingDownMessageKey, map[string]any{"hours": aff_setting.PayoutCoolingHours()})
}

// affPayoutAccountForMethod loads the payout account and enforces the
// cooling-down period of the requested method.
func affPayoutAccountForMethod(tx *gorm.DB, userId int, method string, now int64) (*AffPayoutAccount, error) {
	var account AffPayoutAccount
	err := tx.Where("user_id = ?", userId).First(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrAffPayoutAccountMissing
	}
	if err != nil {
		return nil, err
	}
	switch method {
	case aff_setting.WithdrawMethodAlipay:
		if account.AlipayQrContent == "" || account.AlipayName == "" {
			return nil, ErrAffPayoutAccountMissing
		}
	case aff_setting.WithdrawMethodWechat:
		if account.WechatQrContent == "" || account.WechatName == "" {
			return nil, ErrAffPayoutAccountMissing
		}
	default:
		return nil, ErrAffWithdrawalMethodUnavailable
	}
	// A cooling-down period of zero disables the check: the administrator may
	// review every withdrawal by hand instead.
	if coolingDown := aff_setting.PayoutCoolingSeconds(); coolingDown > 0 && now-account.UpdatedAt < coolingDown {
		return nil, affPayoutAccountCoolingDownError()
	}
	return &account, nil
}

// affPayoutSnapshot renders the frozen payout details stored on the request.
func affPayoutSnapshot(method string, account *AffPayoutAccount) string {
	snapshot := ""
	switch method {
	case aff_setting.WithdrawMethodAlipay:
		snapshot = "alipay\ncode=" + account.AlipayQrContent + "\nname=" + account.AlipayName
	case aff_setting.WithdrawMethodWechat:
		snapshot = "wechat\ncode=" + account.WechatQrContent + "\nname=" + account.WechatName
	}
	if len(snapshot) > affPayoutSnapshotMaxLength {
		return snapshot[:affPayoutSnapshotMaxLength]
	}
	return snapshot
}

// quotaToAmount converts a quota amount into the display-only fiat value.
func quotaToAmount(quota int) float64 {
	if common.QuotaPerUnit <= 0 {
		return 0
	}
	return float64(quota) / common.QuotaPerUnit
}

// ApproveAffWithdrawal moves a pending request to approved. A balance withdrawal
// is converted immediately instead of being marked payable: the inviter wallet
// is credited inside the same transaction and the request becomes paid.
func ApproveAffWithdrawal(withdrawalId int, adminId int) (*AffWithdrawal, error) {
	if withdrawalId <= 0 {
		return nil, ErrAffWithdrawalInvalidRequest
	}
	now := common.GetTimestamp()
	creditedUserId := 0
	creditedQuota := 0
	var withdrawal AffWithdrawal
	err := DB.Transaction(func(tx *gorm.DB) error {
		var current AffWithdrawal
		err := lockForUpdate(tx).Where("id = ?", withdrawalId).First(&current).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrAffWithdrawalNotFound
		}
		if err != nil {
			return err
		}
		if current.Status != AffWithdrawalStatusPending {
			return ErrAffWithdrawalStateConflict
		}
		if adminId > 0 && current.UserId == adminId {
			return ErrAffWithdrawalSelfApproval
		}
		if current.Method == aff_setting.WithdrawMethodBalance {
			result := tx.Model(&AffWithdrawal{}).
				Where("id = ? AND status = ? AND method = ?", current.Id, AffWithdrawalStatusPending, aff_setting.WithdrawMethodBalance).
				Updates(map[string]any{
					"status":       AffWithdrawalStatusPaid,
					"admin_id":     adminId,
					"reviewed_at":  now,
					"paid_at":      now,
					"admin_remark": "Converted to site balance",
				})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrAffWithdrawalStateConflict
			}
			if err := creditAffWalletQuota(tx, current.UserId, current.Quota); err != nil {
				return err
			}
			creditedUserId = current.UserId
			creditedQuota = current.Quota
		} else {
			result := tx.Model(&AffWithdrawal{}).
				Where("id = ? AND status = ?", current.Id, AffWithdrawalStatusPending).
				Updates(map[string]any{
					"status":      AffWithdrawalStatusApproved,
					"admin_id":    adminId,
					"reviewed_at": now,
				})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrAffWithdrawalStateConflict
			}
		}
		return tx.Where("id = ?", current.Id).First(&withdrawal).Error
	})
	if err != nil {
		return nil, err
	}
	if creditedUserId > 0 {
		// Refresh the cached wallet the same way IncreaseUserQuota does; the
		// database write already happened in the transaction above.
		if err := cacheIncrUserQuota(creditedUserId, int64(creditedQuota)); err != nil {
			common.SysError(common.LogText("failed to refresh user quota cache after withdrawal credit: %s", err.Error()))
		}
	}
	return &withdrawal, nil
}

// MarkAffWithdrawalPaid records the manual payout of an approved external
// withdrawal. The payout reference is mandatory because it is the only link
// between the request and the money actually sent.
func MarkAffWithdrawalPaid(withdrawalId int, adminId int, remark string) (*AffWithdrawal, error) {
	remark = strings.TrimSpace(remark)
	if withdrawalId <= 0 {
		return nil, ErrAffWithdrawalInvalidRequest
	}
	if remark == "" {
		return nil, ErrAffWithdrawalRemarkRequired
	}
	now := common.GetTimestamp()
	var withdrawal AffWithdrawal
	err := DB.Transaction(func(tx *gorm.DB) error {
		var current AffWithdrawal
		err := lockForUpdate(tx).Where("id = ?", withdrawalId).First(&current).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrAffWithdrawalNotFound
		}
		if err != nil {
			return err
		}
		if current.Status != AffWithdrawalStatusApproved || current.Method == aff_setting.WithdrawMethodBalance {
			return ErrAffWithdrawalStateConflict
		}
		if adminId > 0 && current.UserId == adminId {
			return ErrAffWithdrawalSelfApproval
		}
		result := tx.Model(&AffWithdrawal{}).
			Where("id = ? AND status = ?", current.Id, AffWithdrawalStatusApproved).
			Updates(map[string]any{
				"status":       AffWithdrawalStatusPaid,
				"admin_id":     adminId,
				"admin_remark": truncateAffRemark(remark),
				"paid_at":      now,
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrAffWithdrawalStateConflict
		}
		return tx.Where("id = ?", current.Id).First(&withdrawal).Error
	})
	if err != nil {
		return nil, err
	}
	return &withdrawal, nil
}

// RejectAffWithdrawal rejects a pending or approved request and refunds the
// reward balance inside the same transaction.
func RejectAffWithdrawal(withdrawalId int, adminId int, remark string) (*AffWithdrawal, error) {
	remark = strings.TrimSpace(remark)
	if withdrawalId <= 0 {
		return nil, ErrAffWithdrawalInvalidRequest
	}
	if remark == "" {
		return nil, ErrAffWithdrawalRemarkRequired
	}
	now := common.GetTimestamp()
	var withdrawal AffWithdrawal
	err := DB.Transaction(func(tx *gorm.DB) error {
		var current AffWithdrawal
		err := lockForUpdate(tx).Where("id = ?", withdrawalId).First(&current).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrAffWithdrawalNotFound
		}
		if err != nil {
			return err
		}
		if current.Status != AffWithdrawalStatusPending && current.Status != AffWithdrawalStatusApproved {
			return ErrAffWithdrawalStateConflict
		}
		result := tx.Model(&AffWithdrawal{}).
			Where("id = ? AND status IN ?", current.Id, []string{AffWithdrawalStatusPending, AffWithdrawalStatusApproved}).
			Updates(map[string]any{
				"status":       AffWithdrawalStatusRejected,
				"admin_id":     adminId,
				"admin_remark": truncateAffRemark(remark),
				"reviewed_at":  now,
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrAffWithdrawalStateConflict
		}
		refunded := tx.Model(&User{}).
			Where("id = ?", current.UserId).
			Update("aff_quota", gorm.Expr("aff_quota + ?", current.Quota))
		if refunded.Error != nil {
			return refunded.Error
		}
		if refunded.RowsAffected != 1 {
			return ErrAffWithdrawalStateConflict
		}
		return tx.Where("id = ?", current.Id).First(&withdrawal).Error
	})
	if err != nil {
		return nil, err
	}
	return &withdrawal, nil
}

// DeleteAffWithdrawal soft-deletes a reviewed withdrawal request.
//
// Only settled requests may be removed: a pending or approved one still owns
// quota that must be paid out or rejected first. The deletion keeps the row for auditing and deliberately leaves
// every balance alone — nothing is refunded and nothing is credited.
func DeleteAffWithdrawal(withdrawalId int, adminId int) (*AffWithdrawal, error) {
	if withdrawalId <= 0 {
		return nil, ErrAffWithdrawalInvalidRequest
	}
	var deleted AffWithdrawal
	err := DB.Transaction(func(tx *gorm.DB) error {
		var current AffWithdrawal
		err := lockForUpdate(tx).Where("id = ?", withdrawalId).First(&current).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrAffWithdrawalNotFound
		}
		if err != nil {
			return err
		}
		// Approved requests still sit in the payout queue: deleting one would
		// hide money that is on its way out and dodge the one-in-flight rule.
		switch current.Status {
		case AffWithdrawalStatusPaid, AffWithdrawalStatusRejected:
		default:
			return ErrAffWithdrawalNotDeletable
		}
		if err := tx.Delete(&AffWithdrawal{}, current.Id).Error; err != nil {
			return err
		}
		deleted = current
		return nil
	})
	if err != nil {
		return nil, err
	}
	// The row is gone from the console, so the log line is the only trace left of
	// who removed it.
	common.SysLog(common.LogText("aff withdrawal #%d (status=%s) deleted by admin #%d", deleted.Id, deleted.Status, adminId))
	return &deleted, nil
}

// creditAffWalletQuota adds quota to the user's wallet inside the caller's
// transaction. It mirrors IncreaseUserQuota's bound check but stays in the same
// transaction so the payout and its credit commit together.
func creditAffWalletQuota(tx *gorm.DB, userId int, quota int) error {
	if quota <= 0 {
		return errors.New("quota must be positive")
	}
	if err := common.ValidateWalletQuota(quota); err != nil {
		return ErrWalletQuotaLimitExceeded
	}
	result := tx.Model(&User{}).
		Where("id = ? AND quota <= ?", userId, common.MaxWalletQuota-quota).
		Update("quota", gorm.Expr("quota + ?", quota))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrWalletQuotaLimitExceeded
	}
	return nil
}

// truncateAffRemark bounds a free-text admin remark to the column width.
func truncateAffRemark(remark string) string {
	runes := []rune(remark)
	if len(runes) <= 255 {
		return remark
	}
	return string(runes[:255])
}

// ListAffWithdrawals returns one page of withdrawal requests plus the total.
func ListAffWithdrawals(filter AffWithdrawalFilter, pageSize int, offset int) ([]AffWithdrawal, int64, error) {
	query := DB.Model(&AffWithdrawal{})
	if filter.UserId > 0 {
		query = query.Where("user_id = ?", filter.UserId)
	}
	if filter.Status != "" {
		query = query.Where("status = ?", filter.Status)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var withdrawals []AffWithdrawal
	err := query.Order("id DESC").Limit(pageSize).Offset(offset).Find(&withdrawals).Error
	if err != nil {
		return nil, 0, err
	}
	for i := range withdrawals {
		username, err := GetUsernameById(withdrawals[i].UserId, false)
		if err != nil {
			common.SysLog(common.LogText("failed to load withdrawal username: %s", err.Error()))
			continue
		}
		withdrawals[i].Username = username
	}
	return withdrawals, total, nil
}

// SumAffWithdrawalInFlight sums the quota of requests still awaiting a decision
// or a manual payout.
func SumAffWithdrawalInFlight(userId int) (int64, error) {
	var total int64
	err := DB.Model(&AffWithdrawal{}).
		Where("user_id = ? AND status IN ?", userId, []string{AffWithdrawalStatusPending, AffWithdrawalStatusApproved}).
		Select("COALESCE(SUM(quota), 0)").
		Scan(&total).Error
	return total, err
}
