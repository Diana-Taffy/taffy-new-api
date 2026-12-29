package model

import (
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// concurrencyQuotaRedisServer is shared by every test in this file: the quota
// cache binds to the client that exists when it is first used, so all tests
// must see the same live server.
var (
	concurrencyQuotaRedisOnce   sync.Once
	concurrencyQuotaRedisServer *miniredis.Miniredis
	concurrencyQuotaRedisClient *redis.Client
)

func useConcurrencyQuotaRedis(t *testing.T) *miniredis.Miniredis {
	t.Helper()

	concurrencyQuotaRedisOnce.Do(func() {
		server, err := miniredis.Run()
		if err != nil {
			panic("start shared miniredis: " + err.Error())
		}
		client := redis.NewClient(&redis.Options{Addr: server.Addr()})
		if err := client.Ping(t.Context()).Err(); err != nil {
			panic("ping shared miniredis: " + err.Error())
		}
		concurrencyQuotaRedisServer = server
		concurrencyQuotaRedisClient = client
	})

	previousEnabled := common.RedisEnabled
	previousRDB := common.RDB
	common.RedisEnabled = true
	common.RDB = concurrencyQuotaRedisClient
	t.Cleanup(func() {
		common.RedisEnabled = previousEnabled
		common.RDB = previousRDB
	})

	concurrencyQuotaRedisServer.FlushAll()
	return concurrencyQuotaRedisServer
}

func createConcurrencyTestPlan(t *testing.T, title string, maxConcurrency int, maxPurchasePerUser int) *SubscriptionPlan {
	t.Helper()
	plan := &SubscriptionPlan{
		Title:              title,
		DurationUnit:       SubscriptionDurationDay,
		DurationValue:      1,
		MaxConcurrency:     maxConcurrency,
		MaxPurchasePerUser: maxPurchasePerUser,
	}
	require.NoError(t, DB.Create(plan).Error)
	return plan
}

func createConcurrencyTestSubscription(t *testing.T, userId int, planId int, status string, endTime int64) {
	t.Helper()
	require.NoError(t, DB.Create(&UserSubscription{
		UserId:    userId,
		PlanId:    planId,
		StartTime: endTime - 3600,
		EndTime:   endTime,
		Status:    status,
	}).Error)
}

// TestConcurrencyQuotaRules pins the allowance arithmetic from
// docs/system_design.md D5/D6 on the real SQL: only active, unexpired
// subscriptions of concurrency plans count, the limit is their SUM and
// expire_at is MIN(end_time).
func TestConcurrencyQuotaRules(t *testing.T) {
	truncateTables(t)
	now := common.GetTimestamp()

	ten := createConcurrencyTestPlan(t, "qa-pass-10", 10, 0)
	twenty := createConcurrencyTestPlan(t, "qa-pass-20", 20, 0)
	plain := createConcurrencyTestPlan(t, "qa-plain", 0, 0)

	t.Run("two active passes sum to 30 and expire_at is MIN", func(t *testing.T) {
		const userId = 51
		createConcurrencyTestSubscription(t, userId, ten.Id, "active", now+7200)
		createConcurrencyTestSubscription(t, userId, twenty.Id, "active", now+3600)

		quota, err := loadUserConcurrencyQuota(userId, now)
		require.NoError(t, err)
		assert.Equal(t, 30, quota.Limit)
		assert.Equal(t, now+3600, quota.ExpireAt, "expire_at must be MIN(end_time)")
	})

	t.Run("an expired pass drops out of the sum", func(t *testing.T) {
		const userId = 52
		createConcurrencyTestSubscription(t, userId, ten.Id, "active", now-60)
		createConcurrencyTestSubscription(t, userId, twenty.Id, "active", now+3600)

		quota, err := loadUserConcurrencyQuota(userId, now)
		require.NoError(t, err)
		assert.Equal(t, 20, quota.Limit, "a pass past end_time grants nothing")
		assert.Equal(t, now+3600, quota.ExpireAt)
	})

	t.Run("a plain plan does not participate", func(t *testing.T) {
		const userId = 53
		createConcurrencyTestSubscription(t, userId, plain.Id, "active", now+3600)

		quota, err := loadUserConcurrencyQuota(userId, now)
		require.NoError(t, err)
		assert.Zero(t, quota.Limit, "max_concurrency=0 is not a concurrency plan")
		assert.Zero(t, quota.ExpireAt, "a user without allowance has no allowance window")
	})

	t.Run("a cancelled pass does not participate", func(t *testing.T) {
		const userId = 54
		createConcurrencyTestSubscription(t, userId, ten.Id, "cancelled", now+3600)

		quota, err := loadUserConcurrencyQuota(userId, now)
		require.NoError(t, err)
		assert.Zero(t, quota.Limit)
	})

	t.Run("a user without subscriptions has no allowance", func(t *testing.T) {
		quota, err := loadUserConcurrencyQuota(55, now)
		require.NoError(t, err)
		assert.Equal(t, UserConcurrencyQuota{}, quota)
	})
}

// TestConcurrencyQuotaCacheLifecycle pins the cache contract: the value is
// cached, InvalidateUserConcurrencyQuota makes a new grant visible at once, and
// PurgeUserConcurrencyQuotaCache (called by plan CRUD) makes a plan edit visible
// for every buyer of that plan.
func TestConcurrencyQuotaCacheLifecycle(t *testing.T) {
	truncateTables(t)
	useConcurrencyQuotaRedis(t)
	const userId = 61
	now := common.GetTimestamp()

	pass := createConcurrencyTestPlan(t, "qa-cache-pass", 10, 0)
	createConcurrencyTestSubscription(t, userId, pass.Id, "active", now+3600)
	InvalidateUserConcurrencyQuota(userId)

	quota, err := GetUserConcurrencyQuota(userId)
	require.NoError(t, err)
	require.Equal(t, 10, quota.Limit)
	assert.Equal(t, now+3600, quota.ExpireAt)

	// Buying a second pass right after must not change the cached value until
	// the write path invalidates it (that is the 15s window the design accepts).
	addOn := createConcurrencyTestPlan(t, "qa-cache-addon", 20, 0)
	createConcurrencyTestSubscription(t, userId, addOn.Id, "active", now+1800)

	stillCached, err := GetUserConcurrencyQuota(userId)
	require.NoError(t, err)
	assert.Equal(t, 10, stillCached.Limit, "the allowance must be served from cache inside the TTL")

	InvalidateUserConcurrencyQuota(userId)
	afterPurchase, err := GetUserConcurrencyQuota(userId)
	require.NoError(t, err)
	assert.Equal(t, 30, afterPurchase.Limit, "a purchase must become visible immediately")
	assert.Equal(t, now+1800, afterPurchase.ExpireAt)

	// A plan edit changes the allowance of every buyer, so plan CRUD purges all.
	require.NoError(t, DB.Model(&SubscriptionPlan{}).Where("id = ?", addOn.Id).
		Updates(map[string]any{"max_concurrency": 5}).Error)
	require.NoError(t, PurgeUserConcurrencyQuotaCache())

	afterPlanEdit, err := GetUserConcurrencyQuota(userId)
	require.NoError(t, err)
	assert.Equal(t, 15, afterPlanEdit.Limit, "a plan edit must reach already sold passes")
}

// TestConcurrencyPlanPurchaseLimitUsesValidInstances pins the MaxPurchasePerUser
// split: a concurrency plan counts only still valid instances (an expired pass
// must not block a new purchase), a plain plan keeps the historical cumulative
// count.
func TestConcurrencyPlanPurchaseLimitUsesValidInstances(t *testing.T) {
	truncateTables(t)
	now := common.GetTimestamp()

	pass := createConcurrencyTestPlan(t, "qa-limit-pass", 1, 1)
	plain := createConcurrencyTestPlan(t, "qa-limit-plain", 0, 1)

	t.Run("a valid concurrency pass blocks a second purchase", func(t *testing.T) {
		const userId = 71
		createConcurrencyTestSubscription(t, userId, pass.Id, "active", now+3600)

		_, err := CreateUserSubscriptionFromPlanTx(DB, userId, pass, "qa")
		require.Error(t, err, "holding one valid instance must hit MaxPurchasePerUser=1")
	})

	t.Run("an expired concurrency pass does not block a new purchase", func(t *testing.T) {
		const userId = 72
		createConcurrencyTestSubscription(t, userId, pass.Id, "expired", now-60)

		created, err := CreateUserSubscriptionFromPlanTx(DB, userId, pass, "qa")
		require.NoError(t, err, "an expired pass consumes no slot, so it must not block a repurchase")
		require.NotNil(t, created)
	})

	t.Run("a plain plan keeps the historical cumulative count", func(t *testing.T) {
		const userId = 73
		createConcurrencyTestSubscription(t, userId, plain.Id, "expired", now-60)

		_, err := CreateUserSubscriptionFromPlanTx(DB, userId, plain, "qa")
		require.Error(t, err, "a plain plan's limit stays cumulative")
	})
}
