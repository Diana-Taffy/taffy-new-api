package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/concurrency"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Fixtures
//
// The slot store and the quota cache are process-wide singletons bound to
// whatever Redis client exists when they are first used, so every test in this
// file shares one miniredis instance and flushes it between tests instead of
// starting a new server per test.
// ---------------------------------------------------------------------------

var (
	concurrencyRedisOnce   sync.Once
	concurrencyRedisServer *miniredis.Miniredis
	concurrencyRedisClient *redis.Client
)

func useConcurrencyRedis(t *testing.T) *miniredis.Miniredis {
	t.Helper()

	concurrencyRedisOnce.Do(func() {
		server, err := miniredis.Run()
		if err != nil {
			panic("start shared miniredis: " + err.Error())
		}
		client := redis.NewClient(&redis.Options{Addr: server.Addr()})
		if err := client.Ping(context.Background()).Err(); err != nil {
			panic("ping shared miniredis: " + err.Error())
		}
		concurrencyRedisServer = server
		concurrencyRedisClient = client
	})

	previousEnabled := common.RedisEnabled
	previousRDB := common.RDB
	common.RedisEnabled = true
	common.RDB = concurrencyRedisClient
	t.Cleanup(func() {
		common.RedisEnabled = previousEnabled
		common.RDB = previousRDB
	})

	concurrencyRedisServer.FlushAll()

	// The quota lookup must be able to run a real query, otherwise every test
	// would pass through the fail-open path for the wrong reason.
	require.NotNil(t, model.DB, "the service test main must initialise model.DB")
	require.NoError(t, model.DB.AutoMigrate(&model.SubscriptionPlan{}, &model.UserSubscription{}))
	return concurrencyRedisServer
}

// seedConcurrencyPlanAndSubscription creates one concurrency plan and one
// active subscription for the user, which is the only way to give a user a
// non-zero limit.
func seedConcurrencyPlanAndSubscription(t *testing.T, userId, planId, maxConcurrency int, endTime int64) {
	t.Helper()

	previousDB := model.DB
	require.NotNil(t, previousDB, "the service test main must initialise model.DB")
	if model.LOG_DB == nil {
		model.LOG_DB = model.DB
	}

	plan := &model.SubscriptionPlan{
		Id:             planId,
		Title:          "qa-day-pass",
		DurationUnit:   model.SubscriptionDurationDay,
		DurationValue:  1,
		MaxConcurrency: maxConcurrency,
	}
	require.NoError(t, model.DB.Create(plan).Error)
	t.Cleanup(func() {
		model.DB.Delete(&model.SubscriptionPlan{}, planId)
		model.DB.Where("user_id = ?", userId).Delete(&model.UserSubscription{})
	})

	subscription := &model.UserSubscription{
		UserId:    userId,
		PlanId:    planId,
		StartTime: common.GetTimestamp(),
		EndTime:   endTime,
		Status:    "active",
	}
	require.NoError(t, model.DB.Create(subscription).Error)
	model.InvalidateUserConcurrencyQuota(userId)
	t.Cleanup(func() { model.InvalidateUserConcurrencyQuota(userId) })
}

// newConcurrencyTestContext builds the gin context the guard reads: the
// authenticated user id and the request id that becomes the ZSET member.
func newConcurrencyTestContext(userId int, requestId string) *gin.Context {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	if userId > 0 {
		c.Set("id", userId)
	}
	if requestId != "" {
		c.Set(common.RequestIdKey, requestId)
	}
	return c
}

func concurrencyMembers(t *testing.T, server *miniredis.Miniredis, userId int) []string {
	t.Helper()
	key := concurrency.RedisKey(userId)
	if !server.Exists(key) {
		return nil
	}
	members, err := server.ZMembers(key)
	require.NoError(t, err)
	return members
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

// TestAcquireConcurrencySlotWithoutQuotaLeavesRedisUntouched pins the "no day
// pass, zero overhead" rule: a user whose limit is 0 must not get a Redis key.
func TestAcquireConcurrencySlotWithoutQuotaLeavesRedisUntouched(t *testing.T) {
	server := useConcurrencyRedis(t)
	const userId = 9101

	slot, limitErr := AcquireConcurrencySlot(newConcurrencyTestContext(userId, "req-no-plan"))

	require.Nil(t, limitErr)
	require.Nil(t, slot, "a user without a concurrency plan must not hold a slot")
	assert.False(t, server.Exists(concurrency.RedisKey(userId)),
		"limit=0 must not create %s", concurrency.RedisKey(userId))
	assert.Empty(t, concurrencyMembers(t, server, userId))
}

// TestAcquireConcurrencySlotRejectsOverLimit pins the rejection payload: the
// third request of a limit=2 user is refused with limit/in_use/expire_at.
func TestAcquireConcurrencySlotRejectsOverLimit(t *testing.T) {
	server := useConcurrencyRedis(t)
	const userId = 9102
	const planId = 9102
	expireAt := common.GetTimestamp() + 3600
	seedConcurrencyPlanAndSubscription(t, userId, planId, 2, expireAt)

	first, firstErr := AcquireConcurrencySlot(newConcurrencyTestContext(userId, "req-1"))
	require.Nil(t, firstErr)
	require.NotNil(t, first, "the first request of a limit=2 user must pass")

	second, secondErr := AcquireConcurrencySlot(newConcurrencyTestContext(userId, "req-2"))
	require.Nil(t, secondErr)
	require.NotNil(t, second, "the second request of a limit=2 user must pass")

	third, thirdErr := AcquireConcurrencySlot(newConcurrencyTestContext(userId, "req-3"))
	require.Nil(t, third, "the third request must be rejected, not silently allowed")
	require.NotNil(t, thirdErr, "over limit must produce a ConcurrencyLimitError")
	assert.Equal(t, 2, thirdErr.Limit)
	assert.Equal(t, 2, thirdErr.InUse)
	assert.Equal(t, expireAt, thirdErr.ExpireAt, "expire_at must be the allowance end (MIN end_time)")
	assert.Equal(t, []string{"r:req-1", "r:req-2"}, concurrencyMembers(t, server, userId),
		"a rejected request must not insert its member")
}

// TestReleaseConcurrencySlotIsIdempotent pins that a released slot can be
// released again (defer + terminal-status hook both run) and that the count
// goes back to zero.
func TestReleaseConcurrencySlotIsIdempotent(t *testing.T) {
	server := useConcurrencyRedis(t)
	const userId = 9103
	const planId = 9103
	seedConcurrencyPlanAndSubscription(t, userId, planId, 1, common.GetTimestamp()+3600)

	slot, limitErr := AcquireConcurrencySlot(newConcurrencyTestContext(userId, "req-once"))
	require.Nil(t, limitErr)
	require.NotNil(t, slot)
	require.Len(t, concurrencyMembers(t, server, userId), 1)

	ReleaseConcurrencySlot(slot)
	ReleaseConcurrencySlot(slot)
	ReleaseConcurrencySlot(nil)

	inUse, err := concurrency.InUse(userId)
	require.NoError(t, err)
	assert.Zero(t, inUse, "double release must not underflow or resurrect a slot")

	again, againErr := AcquireConcurrencySlot(newConcurrencyTestContext(userId, "req-after-release"))
	require.Nil(t, againErr)
	assert.NotNil(t, again, "the released slot must be available again")
}

// TestAttachTaskConcurrencySlotTransfersWithoutDoubling pins the D3 transfer:
// the request member becomes the task member, the count stays at 1 and the
// request member disappears.
func TestAttachTaskConcurrencySlotTransfersWithoutDoubling(t *testing.T) {
	server := useConcurrencyRedis(t)
	const userId = 9104
	const planId = 9104
	seedConcurrencyPlanAndSubscription(t, userId, planId, 1, common.GetTimestamp()+3600)

	slot, limitErr := AcquireConcurrencySlot(newConcurrencyTestContext(userId, "req-submit"))
	require.Nil(t, limitErr)
	require.NotNil(t, slot)

	AttachTaskConcurrencySlot(userId, "req-submit", "task_qa_1")

	assert.Equal(t, []string{"t:task_qa_1"}, concurrencyMembers(t, server, userId),
		"the request member must be replaced by the task member")
	inUse, err := concurrency.InUse(userId)
	require.NoError(t, err)
	assert.Equal(t, 1, inUse, "transferring must not change the slot count")

	// A user at limit=1 can still release the HTTP slot afterwards without
	// touching the task slot.
	ReleaseConcurrencySlot(slot)
	assert.Equal(t, []string{"t:task_qa_1"}, concurrencyMembers(t, server, userId),
		"releasing the already transferred request member must be a no-op")

	ReleaseTaskConcurrencySlot(&model.Task{TaskID: "task_qa_1", UserId: userId})
	assert.Empty(t, concurrencyMembers(t, server, userId), "the terminal task must return its slot")
}

// TestAttachTaskConcurrencySlotNeverInserts pins the transfer guard: a request
// that never claimed a slot (no plan) must not invent one.
func TestAttachTaskConcurrencySlotNeverInserts(t *testing.T) {
	server := useConcurrencyRedis(t)
	const userId = 9105

	AttachTaskConcurrencySlot(userId, "req-unclaimed", "task_unclaimed")

	assert.False(t, server.Exists(concurrency.RedisKey(userId)),
		"a transfer with a missing source must not create the key")
	assert.Empty(t, concurrencyMembers(t, server, userId))
}

// TestAcquireConcurrencySlotFailsOpenOnRedisError pins D7: a broken Redis lets
// the request through instead of failing it.
func TestAcquireConcurrencySlotFailsOpenOnRedisError(t *testing.T) {
	useConcurrencyRedis(t)
	const userId = 9106
	const planId = 9106
	seedConcurrencyPlanAndSubscription(t, userId, planId, 1, common.GetTimestamp()+3600)

	// A second, immediately closed server stands for an unreachable Redis.
	deadServer, err := miniredis.Run()
	require.NoError(t, err)
	deadClient := redis.NewClient(&redis.Options{Addr: deadServer.Addr()})
	deadServer.Close()

	previousRDB := common.RDB
	common.RDB = deadClient
	t.Cleanup(func() {
		_ = deadClient.Close()
		common.RDB = previousRDB
	})

	slot, limitErr := AcquireConcurrencySlot(newConcurrencyTestContext(userId, "req-redis-down"))

	require.Nil(t, limitErr, "a Redis failure must fail open, not reject the request")
	assert.Nil(t, slot, "a fail-open acquisition holds no slot to release")
}

// TestAcquireConcurrencySlotSkipsRedisWhenGuardDisabled pins the rollback
// switch: CONCURRENCY_GUARD_ENABLED=false must bypass the guard entirely.
func TestAcquireConcurrencySlotSkipsRedisWhenGuardDisabled(t *testing.T) {
	server := useConcurrencyRedis(t)
	const userId = 9107
	const planId = 9107
	seedConcurrencyPlanAndSubscription(t, userId, planId, 1, common.GetTimestamp()+3600)

	t.Setenv("CONCURRENCY_GUARD_ENABLED", "false")

	slot, limitErr := AcquireConcurrencySlot(newConcurrencyTestContext(userId, "req-disabled"))

	require.Nil(t, limitErr)
	assert.Nil(t, slot)
	assert.False(t, server.Exists(concurrency.RedisKey(userId)))
}

// TestGetConcurrencyStatusReportsLimitAndUsage pins the self-endpoint view.
func TestGetConcurrencyStatusReportsLimitAndUsage(t *testing.T) {
	useConcurrencyRedis(t)
	const userId = 9108
	const planId = 9108
	expireAt := common.GetTimestamp() + 1800
	seedConcurrencyPlanAndSubscription(t, userId, planId, 3, expireAt)

	empty := GetConcurrencyStatus(userId)
	assert.Equal(t, 3, empty.Limit)
	assert.Equal(t, expireAt, empty.ExpireAt)
	assert.Equal(t, 0, empty.InUse)
	assert.True(t, empty.Enforced)

	slot, limitErr := AcquireConcurrencySlot(newConcurrencyTestContext(userId, "req-status"))
	require.Nil(t, limitErr)
	require.NotNil(t, slot)
	t.Cleanup(func() { ReleaseConcurrencySlot(slot) })

	busy := GetConcurrencyStatus(userId)
	assert.Equal(t, 1, busy.InUse)

	// A user without a concurrency plan reports a zero allowance and no usage,
	// without touching Redis.
	plain := GetConcurrencyStatus(9109)
	assert.Equal(t, ConcurrencyStatus{Enforced: true}, plain)
}

// TestUnreleasedConcurrencySlotIsReclaimedAfterItsDeadline pins the
// crash-recovery bound: a slot nobody released (panic, OOM, killed upstream) is
// dropped once its score is in the past, and the pool key outlives the slot so
// the expiry comes from the score, not from the key disappearing.
func TestUnreleasedConcurrencySlotIsReclaimedAfterItsDeadline(t *testing.T) {
	server := useConcurrencyRedis(t)
	const userId = 9110
	const planId = 9110
	seedConcurrencyPlanAndSubscription(t, userId, planId, 1, common.GetTimestamp()+3600)

	slot, limitErr := AcquireConcurrencySlot(newConcurrencyTestContext(userId, "req-abandoned"))
	require.Nil(t, limitErr)
	require.NotNil(t, slot)

	key := concurrency.RedisKey(userId)
	assert.Greater(t, server.TTL(key), time.Duration(concurrency.SlotTTL(concurrency.SlotKindTask))*time.Second,
		"the pool key must outlive every member deadline")

	// Nobody releases the slot: only its score deadline can free it. Rewriting
	// the score is exactly the state the pool is in once now passes the deadline.
	_, zaddErr := server.ZAdd(key, float64(time.Now().Unix()-1), "r:req-abandoned")
	require.NoError(t, zaddErr)

	stale, err := concurrency.InUse(userId)
	require.NoError(t, err)
	assert.Zero(t, stale, "a slot past its deadline must be dropped")
	assert.Empty(t, concurrencyMembers(t, server, userId))

	reclaimed, reclaimedErr := AcquireConcurrencySlot(newConcurrencyTestContext(userId, "req-reclaimed"))
	require.Nil(t, reclaimedErr)
	assert.NotNil(t, reclaimed, "the reclaimed slot must be usable again")
}
