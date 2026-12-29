package model

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupBatchRedeemFixture(t *testing.T) (userA int, userB int) {
	t.Helper()
	require.NoError(t, DB.AutoMigrate(&Redemption{}, &RedemptionBatchClaim{}))
	require.NoError(t, DB.Session(&gorm.Session{AllowGlobalUpdate: true}).Unscoped().Delete(&RedemptionBatchClaim{}).Error)
	require.NoError(t, DB.Session(&gorm.Session{AllowGlobalUpdate: true}).Unscoped().Delete(&Redemption{}).Error)
	DB.Exec("DELETE FROM users")
	DB.Exec("DELETE FROM logs")
	t.Cleanup(func() {
		require.NoError(t, DB.Session(&gorm.Session{AllowGlobalUpdate: true}).Unscoped().Delete(&RedemptionBatchClaim{}).Error)
		require.NoError(t, DB.Session(&gorm.Session{AllowGlobalUpdate: true}).Unscoped().Delete(&Redemption{}).Error)
		DB.Exec("DELETE FROM users")
		DB.Exec("DELETE FROM logs")
	})

	uA := &User{Username: "batch-user-a", Password: "password", Status: common.UserStatusEnabled, Quota: 0, AffCode: "batch-aff-a"}
	uB := &User{Username: "batch-user-b", Password: "password", Status: common.UserStatusEnabled, Quota: 0, AffCode: "batch-aff-b"}
	require.NoError(t, DB.Create(uA).Error)
	require.NoError(t, DB.Create(uB).Error)
	return uA.Id, uB.Id
}

func TestRedeemBatchLimitPerUserAndCrossBatchIsolation(t *testing.T) {
	userA, userB := setupBatchRedeemFixture(t)
	now := common.GetTimestamp()

	batch1Code1 := "20000000000000000000000000000001"
	batch1Code2 := "20000000000000000000000000000002"
	batch2Code1 := "20000000000000000000000000000003"
	unlimitedCode1 := "20000000000000000000000000000004"
	unlimitedCode2 := "20000000000000000000000000000005"

	codes := []Redemption{
		{Name: "egg-batch-1", Key: batch1Code1, Status: common.RedemptionCodeStatusEnabled, Quota: 100, CreatedTime: now, BatchId: "B20261224-EGG00001", MaxUsesPerUser: 1},
		{Name: "egg-batch-1", Key: batch1Code2, Status: common.RedemptionCodeStatusEnabled, Quota: 100, CreatedTime: now, BatchId: "B20261224-EGG00001", MaxUsesPerUser: 1},
		{Name: "egg-batch-2", Key: batch2Code1, Status: common.RedemptionCodeStatusEnabled, Quota: 200, CreatedTime: now, BatchId: "B20261227-EGG00002", MaxUsesPerUser: 1},
		{Name: "normal-code", Key: unlimitedCode1, Status: common.RedemptionCodeStatusEnabled, Quota: 50, CreatedTime: now, BatchId: "", MaxUsesPerUser: 0},
		{Name: "normal-code", Key: unlimitedCode2, Status: common.RedemptionCodeStatusEnabled, Quota: 50, CreatedTime: now, BatchId: "", MaxUsesPerUser: 0},
	}
	require.NoError(t, DB.Create(&codes).Error)

	// User A redeems first code from batch 1 -> succeeds
	quota, err := Redeem(batch1Code1, userA)
	require.NoError(t, err)
	assert.Equal(t, 100, quota)

	// User A tries second code from batch 1 -> rejected with RedeemBatchLimitError
	_, err = Redeem(batch1Code2, userA)
	require.ErrorIs(t, err, ErrRedeemBatchLimitReached)
	var batchErr *RedeemBatchLimitError
	require.True(t, errors.As(err, &batchErr))
	assert.Equal(t, 1, batchErr.Limit)

	// Rejected code MUST remain unused so another user can redeem it
	var code2 Redemption
	require.NoError(t, DB.First(&code2, "key = ?", batch1Code2).Error)
	assert.Equal(t, common.RedemptionCodeStatusEnabled, code2.Status)
	assert.Equal(t, 0, code2.UsedUserId)

	// User B can redeem batch 1 code 2 -> succeeds
	quota, err = Redeem(batch1Code2, userB)
	require.NoError(t, err)
	assert.Equal(t, 100, quota)

	// User A can still redeem a code from batch 2 (different batch_id) -> succeeds
	quota, err = Redeem(batch2Code1, userA)
	require.NoError(t, err)
	assert.Equal(t, 200, quota)

	// Unlimited codes allow the same user to redeem multiple times
	quota, err = Redeem(unlimitedCode1, userA)
	require.NoError(t, err)
	assert.Equal(t, 50, quota)
	quota, err = Redeem(unlimitedCode2, userA)
	require.NoError(t, err)
	assert.Equal(t, 50, quota)

	var uA, uB User
	require.NoError(t, DB.First(&uA, "id = ?", userA).Error)
	require.NoError(t, DB.First(&uB, "id = ?", userB).Error)
	assert.Equal(t, 400, uA.Quota)
	assert.Equal(t, 100, uB.Quota)
}

func TestRedeemBatchLimitConcurrentSameUserDifferentCodes(t *testing.T) {
	userA, _ := setupBatchRedeemFixture(t)
	now := common.GetTimestamp()

	const codeCount = 5
	keys := make([]string, codeCount)
	for i := range codeCount {
		keys[i] = fmt.Sprintf("3000000000000000000000000000000%d", i+1)
		require.NoError(t, DB.Create(&Redemption{
			Name:           "concurrent-egg",
			Key:            keys[i],
			Status:         common.RedemptionCodeStatusEnabled,
			Quota:          150,
			CreatedTime:    now,
			BatchId:        "B20261224-RACE0001",
			MaxUsesPerUser: 1,
		}).Error)
	}

	var wg sync.WaitGroup
	errs := make([]error, codeCount)
	wg.Add(codeCount)
	for i := range codeCount {
		go func(idx int) {
			defer wg.Done()
			_, errs[idx] = Redeem(keys[idx], userA)
		}(i)
	}
	wg.Wait()

	successCount := 0
	batchLimitErrCount := 0
	for _, err := range errs {
		if err == nil {
			successCount++
		} else if errors.Is(err, ErrRedeemBatchLimitReached) {
			batchLimitErrCount++
		}
	}
	assert.Equal(t, 1, successCount, "only one code in the batch may be redeemed by the same user concurrently")
	assert.GreaterOrEqual(t, batchLimitErrCount, 1, "rejected concurrent attempts should report batch limit")

	var uA User
	require.NoError(t, DB.First(&uA, "id = ?", userA).Error)
	assert.Equal(t, 150, uA.Quota)

	var remainingEnabled int64
	require.NoError(t, DB.Model(&Redemption{}).
		Where("batch_id = ? AND status = ?", "B20261224-RACE0001", common.RedemptionCodeStatusEnabled).
		Count(&remainingEnabled).Error)
	assert.Equal(t, int64(codeCount-1), remainingEnabled, "unclaimed codes must stay enabled for other users")
}

func TestSearchRedemptionsByBatchId(t *testing.T) {
	setupBatchRedeemFixture(t)
	now := common.GetTimestamp()
	require.NoError(t, DB.Create(&[]Redemption{
		{Name: "egg-a", Key: "40000000000000000000000000000001", Status: common.RedemptionCodeStatusEnabled, Quota: 100, CreatedTime: now, BatchId: "B20261224-FINDME01", MaxUsesPerUser: 1},
		{Name: "egg-b", Key: "40000000000000000000000000000002", Status: common.RedemptionCodeStatusEnabled, Quota: 100, CreatedTime: now, BatchId: "B20261224-OTHER002", MaxUsesPerUser: 1},
	}).Error)

	rows, total, err := SearchRedemptions("B20261224-FINDME", "", 0, 10)
	require.NoError(t, err)
	assert.Equal(t, int64(1), total)
	require.Len(t, rows, 1)
	assert.Equal(t, "egg-a", rows[0].Name)
}

func TestRedeemBatchLimitMultiSlotConcurrentAccuracy(t *testing.T) {
	userA, _ := setupBatchRedeemFixture(t)
	now := common.GetTimestamp()

	const codeCount = 4
	keys := make([]string, codeCount)
	for i := range codeCount {
		keys[i] = fmt.Sprintf("5000000000000000000000000000000%d", i+1)
		require.NoError(t, DB.Create(&Redemption{
			Name:           "multi-slot-egg",
			Key:            keys[i],
			Status:         common.RedemptionCodeStatusEnabled,
			Quota:          100,
			CreatedTime:    now,
			BatchId:        "B20261224-SLOT0002",
			MaxUsesPerUser: 2,
		}).Error)
	}

	var wg sync.WaitGroup
	errs := make([]error, codeCount)
	wg.Add(codeCount)
	for i := range codeCount {
		go func(idx int) {
			defer wg.Done()
			_, errs[idx] = Redeem(keys[idx], userA)
		}(i)
	}
	wg.Wait()

	successCount := 0
	for _, err := range errs {
		if err == nil {
			successCount++
		}
	}
	assert.LessOrEqual(t, successCount, 2, "must never exceed max_uses_per_user=2")
	assert.GreaterOrEqual(t, successCount, 1, "at least one concurrent redeem should succeed")

	// Sequential retry of remaining unused codes up to limit 2 must succeed cleanly
	for _, k := range keys {
		if successCount >= 2 {
			break
		}
		if _, err := Redeem(k, userA); err == nil {
			successCount++
		}
	}
	assert.Equal(t, 2, successCount, "user must be able to claim exactly 2 codes from a max_uses_per_user=2 batch")

	var uA User
	require.NoError(t, DB.First(&uA, "id = ?", userA).Error)
	assert.Equal(t, 200, uA.Quota)
}
