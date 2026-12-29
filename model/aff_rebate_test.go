package model

import (
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/aff_setting"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// affTestReset restores the option defaults every test depends on and removes
// the rows the rebate and withdrawal tests write.
func affTestReset(t *testing.T) {
	t.Helper()
	require.NoError(t, DB.AutoMigrate(&AffRebateCursor{}, &AffRebateRecord{}, &AffPayoutAccount{}, &AffWithdrawal{}))
	t.Cleanup(func() {
		DB.Exec("DELETE FROM aff_rebate_cursors")
		DB.Exec("DELETE FROM aff_rebate_records")
		DB.Exec("DELETE FROM aff_payout_accounts")
		DB.Exec("DELETE FROM aff_withdrawals")
		DB.Exec("DELETE FROM top_ups")
		DB.Exec("DELETE FROM users")
		affTestOptions()
	})
	DB.Exec("DELETE FROM aff_rebate_cursors")
	DB.Exec("DELETE FROM aff_rebate_records")
	DB.Exec("DELETE FROM aff_payout_accounts")
	DB.Exec("DELETE FROM aff_withdrawals")
	DB.Exec("DELETE FROM top_ups")
	DB.Exec("DELETE FROM users")
	affTestOptions()
}

// affTestOptions restores the default rebate and withdrawal configuration.
func affTestOptions() {
	aff_setting.SetRebateEnabled(true)
	aff_setting.SetRebateRatio(5)
	aff_setting.SetRebateFreezeDays(7)
	aff_setting.SetRequirePaidInvitee(false)
	aff_setting.SetRebateDailyCapQuota(0)
	aff_setting.SetWithdrawMinQuota(0)
	aff_setting.SetWithdrawMethods("balance,alipay,wechat")
	aff_setting.SetPayoutCoolingHours(aff_setting.DefaultPayoutCoolingHours)
	aff_setting.SetRebateEnabledAt(0)
}

// affTestUser inserts one user row directly; hooks of User.Insert are not needed
// here and would add a registration bonus that hides the rebate amounts.
func affTestUser(t *testing.T, id int, inviterId int, createdAt int64, usedQuota int) *User {
	t.Helper()
	user := &User{
		Id:        id,
		Username:  "affuser" + common.Interface2String(id),
		Password:  "password123",
		AffCode:   "ac" + common.Interface2String(id),
		Status:    common.UserStatusEnabled,
		Role:      common.RoleCommonUser,
		Group:     "default",
		InviterId: inviterId,
		UsedQuota: usedQuota,
		CreatedAt: createdAt,
	}
	require.NoError(t, DB.Create(user).Error)
	return user
}

// affTestSetUsedQuota simulates consumption or a refund on the invitee.
func affTestSetUsedQuota(t *testing.T, userId int, usedQuota int) {
	t.Helper()
	require.NoError(t, DB.Model(&User{}).Where("id = ?", userId).Update("used_quota", usedQuota).Error)
}

// affTestReload reads a user row back from the database.
func affTestReload(t *testing.T, userId int) User {
	t.Helper()
	var user User
	require.NoError(t, DB.Where("id = ?", userId).First(&user).Error)
	return user
}

// affTestRecords loads the invitee rebate ledger ordered oldest first.
func affTestRecords(t *testing.T, inviteeId int) []AffRebateRecord {
	t.Helper()
	var records []AffRebateRecord
	require.NoError(t, DB.Where("invitee_id = ?", inviteeId).Order("id").Find(&records).Error)
	return records
}

func TestAffRebateSettlementCreatesFrozenRebateOncePerDelta(t *testing.T) {
	affTestReset(t)
	now := common.GetTimestamp()
	aff_setting.SetRebateEnabledAt(now - 10)
	// An inviter and an invitee registered after the rebate switch was enabled.
	affTestUser(t, 9001, 0, now-1000, 0)
	affTestUser(t, 9002, 9001, now-5, 0)

	affTestSetUsedQuota(t, 9002, 100000)
	stats, err := RunAffRebateSettlement(now, 100)
	require.NoError(t, err)
	assert.Equal(t, 1, stats.RebatesCreated)

	records := affTestRecords(t, 9002)
	require.Len(t, records, 1)
	assert.Equal(t, 9001, records[0].InviterId)
	assert.EqualValues(t, 100000, records[0].ConsumeQuota)
	assert.Equal(t, 5, records[0].Ratio)
	assert.Equal(t, 5000, records[0].RebateQuota)
	assert.Equal(t, AffRebateStatusFrozen, records[0].Status)
	assert.EqualValues(t, now+7*86400, records[0].AvailableAt, "the freeze window starts at settlement time")

	cursor := AffRebateCursor{}
	require.NoError(t, DB.Where("invitee_id = ?", 9002).First(&cursor).Error)
	assert.EqualValues(t, 100000, cursor.CountedUsedQuota)

	// Running the pass again must not issue a second rebate for the same delta.
	stats, err = RunAffRebateSettlement(now, 100)
	require.NoError(t, err)
	assert.Zero(t, stats.RebatesCreated)
	assert.Len(t, affTestRecords(t, 9002), 1)
}

func TestAffRebateSettlementSkipsInviteesRegisteredBeforeTheSwitch(t *testing.T) {
	affTestReset(t)
	now := common.GetTimestamp()
	aff_setting.SetRebateEnabledAt(now)
	affTestUser(t, 9101, 0, now-1000, 0)
	// Registered before the switch and already consumed 100000.
	affTestUser(t, 9102, 9101, now-500, 100000)

	stats, err := RunAffRebateSettlement(now, 100)
	require.NoError(t, err)
	assert.Zero(t, stats.RebatesCreated)
	assert.Empty(t, affTestRecords(t, 9102))

	cursor := AffRebateCursor{}
	require.NoError(t, DB.Where("invitee_id = ?", 9102).First(&cursor).Error)
	assert.EqualValues(t, 100000, cursor.CountedUsedQuota, "historical consumption is not rewarded retroactively")

	// New consumption after the switch is rewarded from the cursor onwards.
	affTestSetUsedQuota(t, 9102, 120000)
	stats, err = RunAffRebateSettlement(now, 100)
	require.NoError(t, err)
	assert.Equal(t, 1, stats.RebatesCreated)
	records := affTestRecords(t, 9102)
	require.Len(t, records, 1)
	assert.EqualValues(t, 20000, records[0].ConsumeQuota)
	assert.Equal(t, 1000, records[0].RebateQuota)
}

func TestAffRebateSettlementIgnoresTopUpWithoutConsumption(t *testing.T) {
	affTestReset(t)
	now := common.GetTimestamp()
	aff_setting.SetRebateEnabledAt(now - 10)
	affTestUser(t, 9201, 0, now-1000, 0)
	affTestUser(t, 9202, 9201, now-5, 0)
	require.NoError(t, DB.Create(&TopUp{
		UserId:     9202,
		Amount:     100000,
		Money:      1,
		TradeNo:    "aff-topup-no-consume",
		Status:     common.TopUpStatusSuccess,
		CreateTime: now,
	}).Error)
	// The default requires a paid invitee; a top-up alone must not create a rebate.
	aff_setting.SetRequirePaidInvitee(true)

	stats, err := RunAffRebateSettlement(now, 100)
	require.NoError(t, err)
	assert.Zero(t, stats.RebatesCreated)
	assert.Empty(t, affTestRecords(t, 9202))
}

func TestAffRebateSettlementRequiresPaidInviteeWhenEnabled(t *testing.T) {
	affTestReset(t)
	now := common.GetTimestamp()
	aff_setting.SetRebateEnabledAt(now - 10)
	aff_setting.SetRequirePaidInvitee(true)
	affTestUser(t, 9251, 0, now-1000, 0)
	affTestUser(t, 9252, 9251, now-5, 0)

	affTestSetUsedQuota(t, 9252, 100000)
	stats, err := RunAffRebateSettlement(now, 100)
	require.NoError(t, err)
	assert.Zero(t, stats.RebatesCreated, "an invitee without a successful top-up earns nothing")

	// The cursor moved, so the unpaid consumption is never paid out later.
	cursor := AffRebateCursor{}
	require.NoError(t, DB.Where("invitee_id = ?", 9252).First(&cursor).Error)
	assert.EqualValues(t, 100000, cursor.CountedUsedQuota)

	require.NoError(t, DB.Create(&TopUp{
		UserId:     9252,
		Amount:     100000,
		Money:      1,
		TradeNo:    "aff-topup-paid-invitee",
		Status:     common.TopUpStatusSuccess,
		CreateTime: now,
	}).Error)
	affTestSetUsedQuota(t, 9252, 140000)
	stats, err = RunAffRebateSettlement(now, 100)
	require.NoError(t, err)
	assert.Equal(t, 1, stats.RebatesCreated)
	records := affTestRecords(t, 9252)
	require.Len(t, records, 1)
	assert.EqualValues(t, 40000, records[0].ConsumeQuota)
	assert.Equal(t, 2000, records[0].RebateQuota)
}

func TestAffRebateClawbackOnlyReachesFrozenRecordsAndRecordsDebt(t *testing.T) {
	affTestReset(t)
	now := common.GetTimestamp()
	aff_setting.SetRebateEnabledAt(now - 10)
	affTestUser(t, 9301, 0, now-1000, 0)
	affTestUser(t, 9302, 9301, now-5, 0)
	affTestSetUsedQuota(t, 9302, 100000)
	_, err := RunAffRebateSettlement(now, 100)
	require.NoError(t, err)
	require.Len(t, affTestRecords(t, 9302), 1)

	// A refund reduces used_quota while the ratio is now 10%, so the clawback
	// (10000) exceeds the 5000 still frozen.
	aff_setting.SetRebateRatio(10)
	affTestSetUsedQuota(t, 9302, 0)
	stats, err := RunAffRebateSettlement(now, 100)
	require.NoError(t, err)
	assert.Equal(t, 1, stats.ClawedBack)

	records := affTestRecords(t, 9302)
	require.Len(t, records, 1)
	assert.Equal(t, 5000, records[0].RebateQuota, "the original amount stays for auditing")
	assert.Equal(t, 5000, records[0].ReversedQuota)
	assert.Equal(t, AffRebateStatusReversed, records[0].Status)

	cursor := AffRebateCursor{}
	require.NoError(t, DB.Where("invitee_id = ?", 9302).First(&cursor).Error)
	assert.Equal(t, 5000, cursor.PendingReversalQuota, "the part with no frozen record left becomes reversal debt")
	assert.EqualValues(t, 0, cursor.CountedUsedQuota)
	// Nothing was credited to the inviter, so the reward balance cannot go negative.
	assert.Zero(t, affTestReload(t, 9301).AffQuota)

	// Later rebates repay the debt first.
	affTestSetUsedQuota(t, 9302, 100000)
	stats, err = RunAffRebateSettlement(now, 100)
	require.NoError(t, err)
	assert.Equal(t, 1, stats.RebatesCreated)
	records = affTestRecords(t, 9302)
	require.Len(t, records, 2)
	assert.Equal(t, 10000, records[1].RebateQuota)
	assert.Equal(t, 5000, records[1].ReversedQuota, "the outstanding debt is repaid from the new rebate")
	cursor = AffRebateCursor{}
	require.NoError(t, DB.Where("invitee_id = ?", 9302).First(&cursor).Error)
	assert.Zero(t, cursor.PendingReversalQuota)
}

func TestAffRebateUnfreezeCreditsInviterExactlyOnce(t *testing.T) {
	affTestReset(t)
	now := common.GetTimestamp()
	aff_setting.SetRebateEnabledAt(now - 10)
	aff_setting.SetRebateFreezeDays(0)
	affTestUser(t, 9401, 0, now-1000, 0)
	affTestUser(t, 9402, 9401, now-5, 0)
	affTestSetUsedQuota(t, 9402, 100000)
	_, err := RunAffRebateSettlement(now, 100)
	require.NoError(t, err)
	require.Len(t, affTestRecords(t, 9402), 1)

	stats, err := RunAffRebateSettlement(now, 100)
	require.NoError(t, err)
	assert.Equal(t, 1, stats.UnfrozenRecords)
	inviter := affTestReload(t, 9401)
	assert.Equal(t, 5000, inviter.AffQuota)
	assert.Equal(t, 5000, inviter.AffHistoryQuota)

	stats, err = RunAffRebateSettlement(now, 100)
	require.NoError(t, err)
	assert.Zero(t, stats.UnfrozenRecords)
	inviter = affTestReload(t, 9401)
	assert.Equal(t, 5000, inviter.AffQuota, "a repeated pass must not credit twice")
	assert.Equal(t, 5000, inviter.AffHistoryQuota)
	records := affTestRecords(t, 9402)
	assert.Equal(t, AffRebateStatusAvailable, records[0].Status)
}

func TestAffRebateUnfreezeCancelsRecordsOfDisabledInvitee(t *testing.T) {
	affTestReset(t)
	now := common.GetTimestamp()
	aff_setting.SetRebateEnabledAt(now - 10)
	aff_setting.SetRebateFreezeDays(0)
	affTestUser(t, 9501, 0, now-1000, 0)
	affTestUser(t, 9502, 9501, now-5, 0)
	affTestSetUsedQuota(t, 9502, 100000)
	_, err := RunAffRebateSettlement(now, 100)
	require.NoError(t, err)

	require.NoError(t, DB.Model(&User{}).Where("id = ?", 9502).Update("status", common.UserStatusDisabled).Error)
	stats, err := RunAffRebateSettlement(now, 100)
	require.NoError(t, err)
	assert.Equal(t, 1, stats.CancelledRecords)
	assert.Zero(t, stats.UnfrozenRecords)

	records := affTestRecords(t, 9502)
	require.Len(t, records, 1)
	assert.Equal(t, AffRebateStatusCancelled, records[0].Status)
	inviter := affTestReload(t, 9501)
	assert.Zero(t, inviter.AffQuota, "a cancelled rebate is never credited")
	assert.Zero(t, inviter.AffHistoryQuota)
}

func TestAffWithdrawalGuardsBalanceAndDuplicateRequests(t *testing.T) {
	affTestReset(t)
	now := common.GetTimestamp()
	inviter := affTestUser(t, 9601, 0, now-1000, 0)
	require.NoError(t, DB.Model(&User{}).Where("id = ?", inviter.Id).Update("aff_quota", 1000000).Error)
	minQuota := aff_setting.WithdrawMinQuota()
	require.Positive(t, minQuota)

	_, err := CreateAffWithdrawal(AffWithdrawalRequest{UserId: inviter.Id, Method: aff_setting.WithdrawMethodBalance, Quota: minQuota - 1})
	assert.ErrorIs(t, err, ErrAffWithdrawalBelowMinimum)

	_, err = CreateAffWithdrawal(AffWithdrawalRequest{UserId: inviter.Id, Method: aff_setting.WithdrawMethodBalance, Quota: 1000000 + 1})
	assert.ErrorIs(t, err, ErrAffWithdrawalQuotaInsufficient)

	first, err := CreateAffWithdrawal(AffWithdrawalRequest{UserId: inviter.Id, Method: aff_setting.WithdrawMethodBalance, Quota: minQuota})
	require.NoError(t, err)
	assert.Equal(t, AffWithdrawalStatusPending, first.Status)
	assert.Equal(t, minQuota, affTestReload(t, inviter.Id).AffQuota, "the reward balance is debited at application time")

	_, err = CreateAffWithdrawal(AffWithdrawalRequest{UserId: inviter.Id, Method: aff_setting.WithdrawMethodBalance, Quota: minQuota})
	assert.ErrorIs(t, err, ErrAffWithdrawalInProgress)
	assert.Equal(t, minQuota, affTestReload(t, inviter.Id).AffQuota, "a rejected duplicate must not debit again")
}

func TestAffWithdrawalConcurrentApplicationsDebitOnce(t *testing.T) {
	affTestReset(t)
	now := common.GetTimestamp()
	inviter := affTestUser(t, 9701, 0, now-1000, 0)
	require.NoError(t, DB.Model(&User{}).Where("id = ?", inviter.Id).Update("aff_quota", 1000000).Error)
	quota := aff_setting.WithdrawMinQuota()

	var (
		waitGroup sync.WaitGroup
		mu        sync.Mutex
		succeeded int
	)
	for range 2 {
		waitGroup.Go(func() {
			_, err := CreateAffWithdrawal(AffWithdrawalRequest{UserId: inviter.Id, Method: aff_setting.WithdrawMethodBalance, Quota: quota})
			if err == nil {
				mu.Lock()
				succeeded++
				mu.Unlock()
			}
		})
	}
	waitGroup.Wait()

	assert.Equal(t, 1, succeeded, "only one request may be in flight")
	assert.Equal(t, 1000000-quota, affTestReload(t, inviter.Id).AffQuota)
	var inFlight int64
	require.NoError(t, DB.Model(&AffWithdrawal{}).Where("user_id = ?", inviter.Id).Count(&inFlight).Error)
	assert.EqualValues(t, 1, inFlight)
}

func TestAffWithdrawalReviewTransitionsAreFinalAndIdempotent(t *testing.T) {
	affTestReset(t)
	now := common.GetTimestamp()
	inviter := affTestUser(t, 9801, 0, now-1000, 0)
	require.NoError(t, DB.Model(&User{}).Where("id = ?", inviter.Id).Update("aff_quota", 2000000).Error)
	quota := aff_setting.WithdrawMinQuota()

	// Balance withdrawal: approval converts the reward into wallet quota and the
	// request ends as paid, because an internal conversion is not a payout.
	balanceWithdrawal, err := CreateAffWithdrawal(AffWithdrawalRequest{UserId: inviter.Id, Method: aff_setting.WithdrawMethodBalance, Quota: quota})
	require.NoError(t, err)
	paid, err := ApproveAffWithdrawal(balanceWithdrawal.Id, 1)
	require.NoError(t, err)
	assert.Equal(t, AffWithdrawalStatusPaid, paid.Status)
	assert.Positive(t, paid.PaidAt)
	assert.Equal(t, quota, affTestReload(t, inviter.Id).Quota)

	_, err = ApproveAffWithdrawal(balanceWithdrawal.Id, 1)
	assert.ErrorIs(t, err, ErrAffWithdrawalStateConflict)
	assert.Equal(t, quota, affTestReload(t, inviter.Id).Quota, "a repeated approval must not credit twice")
	_, err = MarkAffWithdrawalPaid(balanceWithdrawal.Id, 1, "TXN-1")
	assert.ErrorIs(t, err, ErrAffWithdrawalStateConflict)

	// External withdrawal: approve then mark paid with a mandatory reference.
	_, err = SaveAffPayoutAccount(inviter.Id, "https://qr.alipay.com/abc123", "Zhang San", "", "")
	require.NoError(t, err)
	require.NoError(t, DB.Model(&AffPayoutAccount{}).Where("user_id = ?", inviter.Id).
		Update("updated_at", now-24*3600-1).Error)
	externalWithdrawal, err := CreateAffWithdrawal(AffWithdrawalRequest{UserId: inviter.Id, Method: aff_setting.WithdrawMethodAlipay, Quota: quota})
	require.NoError(t, err)
	assert.Contains(t, externalWithdrawal.PayoutSnapshot, "qr.alipay.com")

	_, err = MarkAffWithdrawalPaid(externalWithdrawal.Id, 1, "TXN-2")
	assert.ErrorIs(t, err, ErrAffWithdrawalStateConflict, "a pending request cannot be marked paid")

	approved, err := ApproveAffWithdrawal(externalWithdrawal.Id, 1)
	require.NoError(t, err)
	assert.Equal(t, AffWithdrawalStatusApproved, approved.Status)
	_, err = ApproveAffWithdrawal(externalWithdrawal.Id, 1)
	assert.ErrorIs(t, err, ErrAffWithdrawalStateConflict)

	_, err = MarkAffWithdrawalPaid(externalWithdrawal.Id, 1, "   ")
	assert.ErrorIs(t, err, ErrAffWithdrawalRemarkRequired)
	paidExternal, err := MarkAffWithdrawalPaid(externalWithdrawal.Id, 1, "TXN-2")
	require.NoError(t, err)
	assert.Equal(t, AffWithdrawalStatusPaid, paidExternal.Status)
	assert.Equal(t, "TXN-2", paidExternal.AdminRemark)
	_, err = MarkAffWithdrawalPaid(externalWithdrawal.Id, 1, "TXN-3")
	assert.ErrorIs(t, err, ErrAffWithdrawalStateConflict)

	// Rejection refunds the reward balance exactly once.
	refundWithdrawal, err := CreateAffWithdrawal(AffWithdrawalRequest{UserId: inviter.Id, Method: aff_setting.WithdrawMethodBalance, Quota: quota})
	require.NoError(t, err)
	beforeRefund := affTestReload(t, inviter.Id).AffQuota
	rejected, err := RejectAffWithdrawal(refundWithdrawal.Id, 1, "Duplicate request")
	require.NoError(t, err)
	assert.Equal(t, AffWithdrawalStatusRejected, rejected.Status)
	assert.Equal(t, beforeRefund+quota, affTestReload(t, inviter.Id).AffQuota)
	_, err = RejectAffWithdrawal(refundWithdrawal.Id, 1, "Duplicate request")
	assert.ErrorIs(t, err, ErrAffWithdrawalStateConflict)
	assert.Equal(t, beforeRefund+quota, affTestReload(t, inviter.Id).AffQuota, "a repeated rejection must not refund twice")
}

func TestAffWithdrawalRejectsFreshlyChangedPayoutAccount(t *testing.T) {
	affTestReset(t)
	now := common.GetTimestamp()
	inviter := affTestUser(t, 9901, 0, now-1000, 0)
	require.NoError(t, DB.Model(&User{}).Where("id = ?", inviter.Id).Update("aff_quota", 2000000).Error)
	quota := aff_setting.WithdrawMinQuota()

	_, err := CreateAffWithdrawal(AffWithdrawalRequest{UserId: inviter.Id, Method: aff_setting.WithdrawMethodAlipay, Quota: quota})
	assert.ErrorIs(t, err, ErrAffPayoutAccountMissing)

	_, err = SaveAffPayoutAccount(inviter.Id, "https://qr.alipay.com/abc123", "Zhang San", "", "")
	require.NoError(t, err)
	_, err = CreateAffWithdrawal(AffWithdrawalRequest{UserId: inviter.Id, Method: aff_setting.WithdrawMethodAlipay, Quota: quota})
	require.Error(t, err)
	var coolingDown *common.Message
	require.ErrorAs(t, err, &coolingDown)
	assert.Equal(t, CoolingDownMessageKey, coolingDown.Key)
	assert.EqualValues(t, aff_setting.DefaultPayoutCoolingHours, coolingDown.Params["hours"])

	// Invalid payment code content is refused before it reaches the database.
	_, err = SaveAffPayoutAccount(inviter.Id, "https://example.com/not-alipay", "Zhang San", "", "")
	assert.ErrorIs(t, err, ErrAffPayoutAccountInvalid)
	_, err = SaveAffPayoutAccount(inviter.Id, "wxp://wechat-code", "Li Si", "wxp://wechat-code", "Li Si")
	assert.ErrorIs(t, err, ErrAffPayoutAccountInvalid)

	require.NoError(t, DB.Model(&AffPayoutAccount{}).Where("user_id = ?", inviter.Id).
		Update("updated_at", now-24*3600-1).Error)
	withdrawal, err := CreateAffWithdrawal(AffWithdrawalRequest{UserId: inviter.Id, Method: aff_setting.WithdrawMethodAlipay, Quota: quota})
	require.NoError(t, err)
	assert.Equal(t, AffWithdrawalStatusPending, withdrawal.Status)
}

func TestAffWithdrawalAllowsImmediateWithdrawalWhenCoolingIsDisabled(t *testing.T) {
	affTestReset(t)
	aff_setting.SetPayoutCoolingHours(0)
	t.Cleanup(func() { aff_setting.SetPayoutCoolingHours(aff_setting.DefaultPayoutCoolingHours) })

	now := common.GetTimestamp()
	inviter := affTestUser(t, 9902, 0, now-1000, 0)
	require.NoError(t, DB.Model(&User{}).Where("id = ?", inviter.Id).Update("aff_quota", 2000000).Error)
	quota := aff_setting.WithdrawMinQuota()

	_, err := SaveAffPayoutAccount(inviter.Id, "https://qr.alipay.com/abc123", "Zhang San", "", "")
	require.NoError(t, err)

	// Zero hours means no cooling-down period at all: the brand new account is usable.
	withdrawal, err := CreateAffWithdrawal(AffWithdrawalRequest{UserId: inviter.Id, Method: aff_setting.WithdrawMethodAlipay, Quota: quota})
	require.NoError(t, err)
	assert.Equal(t, AffWithdrawalStatusPending, withdrawal.Status)
	assert.Zero(t, aff_setting.PayoutCoolingSeconds())
}

func TestPayoutCoolingHoursClampsTheConfiguredWindow(t *testing.T) {
	affTestReset(t)
	t.Cleanup(func() { aff_setting.SetPayoutCoolingHours(aff_setting.DefaultPayoutCoolingHours) })

	assert.EqualValues(t, 24*3600, aff_setting.PayoutCoolingSeconds())

	aff_setting.SetPayoutCoolingHours(0)
	assert.Zero(t, aff_setting.PayoutCoolingSeconds())

	aff_setting.SetPayoutCoolingHours(-5)
	assert.Equal(t, 0, aff_setting.PayoutCoolingHours(), "a negative value means disabled")

	aff_setting.SetPayoutCoolingHours(999)
	assert.EqualValues(t, aff_setting.MaxPayoutCoolingHours*3600, aff_setting.PayoutCoolingSeconds())
}

func TestDeleteAffWithdrawalOnlyAllowsReviewedRecords(t *testing.T) {
	affTestReset(t)
	now := common.GetTimestamp()
	user := affTestUser(t, 9905, 0, now-1000, 0)
	require.NoError(t, DB.Model(&User{}).Where("id = ?", user.Id).
		Updates(map[string]any{"aff_quota": 3000000, "aff_history": 7000000}).Error)

	insert := func(status string) *AffWithdrawal {
		row := &AffWithdrawal{
			UserId:         user.Id,
			Quota:          500000,
			AmountSnapshot: 1,
			Method:         aff_setting.WithdrawMethodAlipay,
			Status:         status,
			CreatedAt:      now,
		}
		require.NoError(t, DB.Create(row).Error)
		return row
	}

	// A pending request still owns quota: it must be settled before it can go.
	pending := insert(AffWithdrawalStatusPending)
	_, err := DeleteAffWithdrawal(pending.Id, 1)
	assert.ErrorIs(t, err, ErrAffWithdrawalNotDeletable)

	// An approved request is already on its way out: deleting it would hide the
	// payout and dodge the one-in-flight rule.
	approved := insert(AffWithdrawalStatusApproved)
	_, err = DeleteAffWithdrawal(approved.Id, 1)
	assert.ErrorIs(t, err, ErrAffWithdrawalNotDeletable)

	paid := insert(AffWithdrawalStatusPaid)
	rejected := insert(AffWithdrawalStatusRejected)
	for _, row := range []*AffWithdrawal{paid, rejected} {
		deleted, err := DeleteAffWithdrawal(row.Id, 1)
		require.NoError(t, err)
		assert.Equal(t, row.Id, deleted.Id)
		assert.Equal(t, row.Status, deleted.Status)
	}

	// The console no longer lists the removed rows; pending and approved stay.
	listed, total, err := ListAffWithdrawals(AffWithdrawalFilter{UserId: user.Id}, 10, 0)
	require.NoError(t, err)
	assert.EqualValues(t, 2, total)
	require.Len(t, listed, 2)
	assert.ElementsMatch(t, []int{pending.Id, approved.Id}, []int{listed[0].Id, listed[1].Id})

	// Deleting a record never moves money.
	reloaded := affTestReload(t, user.Id)
	assert.EqualValues(t, 3000000, reloaded.AffQuota)
	assert.EqualValues(t, 7000000, reloaded.AffHistoryQuota)

	// A second delete finds nothing: the row is only soft-deleted.
	_, err = DeleteAffWithdrawal(paid.Id, 1)
	assert.ErrorIs(t, err, ErrAffWithdrawalNotFound)

	// The row survives in the table for auditing.
	var softDeleted AffWithdrawal
	require.NoError(t, DB.Unscoped().Where("id = ?", paid.Id).First(&softDeleted).Error)
	assert.True(t, softDeleted.DeletedAt.Valid)
}

func TestAffRebateRecordKeepsTheRatioSnapshot(t *testing.T) {
	affTestReset(t)
	now := common.GetTimestamp()
	aff_setting.SetRebateEnabledAt(now - 10)
	affTestUser(t, 9951, 0, now-1000, 0)
	affTestUser(t, 9952, 9951, now-5, 0)
	affTestSetUsedQuota(t, 9952, 100000)
	_, err := RunAffRebateSettlement(now, 100)
	require.NoError(t, err)

	aff_setting.SetRebateRatio(20)
	require.NoError(t, DB.Model(&User{}).Where("id = ?", 9952).Update("used_quota", 200000).Error)
	_, err = RunAffRebateSettlement(now, 100)
	require.NoError(t, err)

	records := affTestRecords(t, 9952)
	require.Len(t, records, 2)
	assert.Equal(t, 5, records[0].Ratio, "a later ratio change must not rewrite history")
	assert.Equal(t, 5000, records[0].RebateQuota)
	assert.Equal(t, 20, records[1].Ratio)
	assert.Equal(t, 20000, records[1].RebateQuota)
}

func TestAffRebateDailyCapTruncatesRebate(t *testing.T) {
	affTestReset(t)
	now := common.GetTimestamp()
	aff_setting.SetRebateEnabledAt(now - 10)
	aff_setting.SetRebateDailyCapQuota(3000)
	affTestUser(t, 9971, 0, now-1000, 0)
	affTestUser(t, 9972, 9971, now-5, 0)
	affTestSetUsedQuota(t, 9972, 100000)

	_, err := RunAffRebateSettlement(now, 100)
	require.NoError(t, err)
	records := affTestRecords(t, 9972)
	require.Len(t, records, 1)
	assert.Equal(t, 3000, records[0].RebateQuota, "the daily cap truncates the generated rebate")

	affTestSetUsedQuota(t, 9972, 200000)
	_, err = RunAffRebateSettlement(now, 100)
	require.NoError(t, err)
	assert.Len(t, affTestRecords(t, 9972), 1, "the cap is already reached for the day")
}

func TestAffRebateSettlementIgnoresDisabledSwitch(t *testing.T) {
	affTestReset(t)
	now := common.GetTimestamp()
	aff_setting.SetRebateEnabledAt(now - 10)
	aff_setting.SetRebateEnabled(false)
	affTestUser(t, 9981, 0, now-1000, 0)
	affTestUser(t, 9982, 9981, now-5, 0)
	affTestSetUsedQuota(t, 9982, 100000)

	stats, err := RunAffRebateSettlement(now, 100)
	require.NoError(t, err)
	assert.Zero(t, stats.Scanned)
	assert.Empty(t, affTestRecords(t, 9982))
}
