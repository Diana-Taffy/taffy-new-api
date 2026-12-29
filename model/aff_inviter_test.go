package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/aff_setting"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// affTestCursor loads the settlement cursor of one invitee.
func affTestCursor(t *testing.T, inviteeId int) AffRebateCursor {
	t.Helper()
	var cursor AffRebateCursor
	require.NoError(t, DB.Where("invitee_id = ?", inviteeId).First(&cursor).Error)
	return cursor
}

func TestRebindAffInviterMovesTheCursorWithoutPayingForHistory(t *testing.T) {
	affTestReset(t)
	now := common.GetTimestamp()
	// Both invitees register after the rebate switch, so settlement considers them.
	aff_setting.SetRebateEnabledAt(now - 1000)
	affTestUser(t, 9201, 0, now-1000, 0)
	affTestUser(t, 9202, 0, now-1000, 0)
	affTestUser(t, 9203, 9201, now-900, 0)

	// The invitee already consumed 300000 under the first inviter.
	affTestSetUsedQuota(t, 9203, 300000)
	require.NoError(t, DB.Create(&AffRebateCursor{
		InviteeId:            9203,
		InviterId:            9201,
		CountedUsedQuota:     300000,
		PendingReversalQuota: 7,
		CreatedAt:            now,
		UpdatedAt:            now,
	}).Error)

	oldInviter, err := RebindAffInviter(9203, 9202)
	require.NoError(t, err)
	assert.Equal(t, 9201, oldInviter)

	assert.Equal(t, 9202, affTestReload(t, 9203).InviterId)

	cursor := affTestCursor(t, 9203)
	assert.Equal(t, 9202, cursor.InviterId, "the cursor follows the new inviter")
	assert.EqualValues(t, 300000, cursor.CountedUsedQuota, "history must be marked as already counted")
	assert.Equal(t, 7, cursor.PendingReversalQuota, "a pending clawback is not abandoned")

	// A later settlement only pays for what happens after the rebind.
	affTestSetUsedQuota(t, 9203, 400000)
	stats, err := RunAffRebateSettlement(now, 100)
	require.NoError(t, err)
	assert.Equal(t, 1, stats.RebatesCreated)

	records := affTestRecords(t, 9203)
	require.Len(t, records, 1)
	assert.Equal(t, 9202, records[0].InviterId, "the new inviter earns from the rebind onwards")
	assert.EqualValues(t, 100000, records[0].ConsumeQuota, "the pre-rebind usage is not billed again")
}

func TestRebindAffInviterRejectsInvalidTargets(t *testing.T) {
	affTestReset(t)
	now := common.GetTimestamp()
	affTestUser(t, 9211, 0, now-1000, 0)
	disabled := affTestUser(t, 9212, 0, now-1000, 0)
	require.NoError(t, DB.Model(&User{}).Where("id = ?", disabled.Id).Update("status", common.UserStatusDisabled).Error)

	_, err := RebindAffInviter(9211, 9211)
	assert.ErrorIs(t, err, ErrAffInviterSelf)

	_, err = RebindAffInviter(9211, 999999)
	assert.ErrorIs(t, err, ErrAffInviterInvalid)

	_, err = RebindAffInviter(9211, 9212)
	assert.ErrorIs(t, err, ErrAffInviterInvalid, "a disabled user cannot be an inviter")

	_, err = RebindAffInviter(999999, 9211)
	assert.ErrorIs(t, err, ErrAffInviterUserNotFound)
}

func TestRebindAffInviterUnbindsAndKeepsHistory(t *testing.T) {
	affTestReset(t)
	now := common.GetTimestamp()
	affTestUser(t, 9221, 0, now-1000, 0)
	affTestUser(t, 9222, 9221, now-900, 0)
	require.NoError(t, DB.Create(&AffRebateCursor{
		InviteeId:        9222,
		InviterId:        9221,
		CountedUsedQuota: 50000,
		CreatedAt:        now,
		UpdatedAt:        now,
	}).Error)
	// A rebate that was already booked keeps its original inviter.
	require.NoError(t, DB.Create(&AffRebateRecord{
		InviterId:    9221,
		InviteeId:    9222,
		ConsumeQuota: 50000,
		Ratio:        5,
		RebateQuota:  2500,
		Status:       AffRebateStatusAvailable,
		AvailableAt:  now,
		CreatedAt:    now,
		UpdatedAt:    now,
	}).Error)

	oldInviter, err := RebindAffInviter(9222, 0)
	require.NoError(t, err)
	assert.Equal(t, 9221, oldInviter)

	assert.Zero(t, affTestReload(t, 9222).InviterId)
	assert.Zero(t, affTestCursor(t, 9222).InviterId)

	records := affTestRecords(t, 9222)
	require.Len(t, records, 1)
	assert.Equal(t, 9221, records[0].InviterId, "booked commission is never re-attributed")
	assert.EqualValues(t, 2500, records[0].RebateQuota)
}

func TestRebindAffInviterDoesNotCreateACursor(t *testing.T) {
	affTestReset(t)
	now := common.GetTimestamp()
	affTestUser(t, 9231, 0, now-1000, 0)
	affTestUser(t, 9232, 0, now-900, 0)

	_, err := RebindAffInviter(9232, 9231)
	require.NoError(t, err)
	assert.Equal(t, 9231, affTestReload(t, 9232).InviterId)

	var count int64
	require.NoError(t, DB.Model(&AffRebateCursor{}).Where("invitee_id = ?", 9232).Count(&count).Error)
	assert.Zero(t, count, "the first settlement creates the cursor, not the rebind")
}

func TestRebindAffInviterIsANoOpForTheSameInviter(t *testing.T) {
	affTestReset(t)
	now := common.GetTimestamp()
	affTestUser(t, 9241, 0, now-1000, 0)
	affTestUser(t, 9242, 9241, now-900, 0)
	require.NoError(t, DB.Create(&AffRebateCursor{
		InviteeId:        9242,
		InviterId:        9241,
		CountedUsedQuota: 1000,
		CreatedAt:        now,
		UpdatedAt:        now,
	}).Error)
	affTestSetUsedQuota(t, 9242, 9000)

	oldInviter, err := RebindAffInviter(9242, 9241)
	require.NoError(t, err)
	assert.Equal(t, 9241, oldInviter)
	// Re-selecting the same inviter must not hand them the skipped usage.
	assert.EqualValues(t, 1000, affTestCursor(t, 9242).CountedUsedQuota)
}
