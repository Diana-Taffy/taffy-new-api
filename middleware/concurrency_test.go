package middleware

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
	"github.com/glebarez/sqlite"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// concurrencyGuardRedisOnce keeps one miniredis alive for the whole package run:
// the slot store and the quota cache bind to the client that exists when they
// are first used, so a per-test server would leave them pointing at a closed
// connection.
var (
	concurrencyGuardRedisOnce   sync.Once
	concurrencyGuardRedisServer *miniredis.Miniredis
	concurrencyGuardRedisClient *redis.Client
)

func useConcurrencyGuardRedis(t *testing.T) *miniredis.Miniredis {
	t.Helper()

	concurrencyGuardRedisOnce.Do(func() {
		server, err := miniredis.Run()
		if err != nil {
			panic("start shared miniredis: " + err.Error())
		}
		client := redis.NewClient(&redis.Options{Addr: server.Addr()})
		if err := client.Ping(context.Background()).Err(); err != nil {
			panic("ping shared miniredis: " + err.Error())
		}
		concurrencyGuardRedisServer = server
		concurrencyGuardRedisClient = client
	})

	previousEnabled := common.RedisEnabled
	previousRDB := common.RDB
	common.RedisEnabled = true
	common.RDB = concurrencyGuardRedisClient
	t.Cleanup(func() {
		common.RedisEnabled = previousEnabled
		common.RDB = previousRDB
	})

	concurrencyGuardRedisServer.FlushAll()
	return concurrencyGuardRedisServer
}

// useConcurrencyGuardDB installs a dedicated sqlite database holding one plan
// and one active subscription, so the guard resolves a real limit.
func useConcurrencyGuardDB(t *testing.T, userId int, limit int, expireAt int64) {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	previousDB := model.DB
	previousLogDB := model.LOG_DB
	model.DB = db
	model.LOG_DB = db
	t.Cleanup(func() {
		if sqlDB, dbErr := db.DB(); dbErr == nil {
			_ = sqlDB.Close()
		}
		model.DB = previousDB
		model.LOG_DB = previousLogDB
		model.InvalidateUserConcurrencyQuota(userId)
	})

	require.NoError(t, db.AutoMigrate(&model.SubscriptionPlan{}, &model.UserSubscription{}))
	if limit > 0 {
		plan := &model.SubscriptionPlan{
			Title:          "qa-concurrency-day-pass",
			DurationUnit:   model.SubscriptionDurationDay,
			DurationValue:  1,
			MaxConcurrency: limit,
		}
		require.NoError(t, db.Create(plan).Error)
		require.NoError(t, db.Create(&model.UserSubscription{
			UserId:    userId,
			PlanId:    plan.Id,
			StartTime: common.GetTimestamp(),
			EndTime:   expireAt,
			Status:    "active",
		}).Error)
	}
	// The allowance is cached for 15s; never inherit another test's value.
	model.InvalidateUserConcurrencyQuota(userId)
}

func performConcurrencyGuardRequest(engine *gin.Engine, path string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, path, nil)
	engine.ServeHTTP(recorder, request)
	return recorder
}

// newConcurrencyGuardEngine mounts the guard behind a fake authentication
// handler, exactly like the routers do (guard after TokenAuth).
func newConcurrencyGuardEngine(userId int, handler gin.HandlerFunc) *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(gin.Recovery())
	engine.POST(
		"/v1/inference",
		func(c *gin.Context) { c.Set("id", userId) },
		ConcurrencyGuard(),
		handler,
	)
	return engine
}

// TestConcurrencyGuardRejectsOverLimitWithStructuredBody pins the 429 contract
// the dashboard parses: status, error.code and the three numbers.
func TestConcurrencyGuardRejectsOverLimitWithStructuredBody(t *testing.T) {
	server := useConcurrencyGuardRedis(t)
	const userId = 9201
	expireAt := common.GetTimestamp() + 3600
	useConcurrencyGuardDB(t, userId, 1, expireAt)

	// One request is already in flight.
	held, err := concurrency.Acquire(userId, 1, concurrency.SlotKindHTTP, concurrency.MemberRequestSuffix("held"))
	require.NoError(t, err)
	require.True(t, held.Allowed)

	handlerCalls := 0
	engine := newConcurrencyGuardEngine(userId, func(c *gin.Context) {
		handlerCalls++
		c.Status(http.StatusNoContent)
	})

	recorder := performConcurrencyGuardRequest(engine, "/v1/inference")

	require.Equal(t, http.StatusTooManyRequests, recorder.Code, recorder.Body.String())
	assert.Zero(t, handlerCalls, "a rejected request must not reach the handler")

	var body struct {
		Error struct {
			Message  string `json:"message"`
			Type     string `json:"type"`
			Code     string `json:"code"`
			Limit    int    `json:"limit"`
			InUse    int    `json:"in_use"`
			ExpireAt int64  `json:"expire_at"`
		} `json:"error"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &body))
	assert.Equal(t, "concurrency_limit_exceeded", body.Error.Code)
	assert.Equal(t, "new_api_error", body.Error.Type)
	assert.Equal(t, 1, body.Error.Limit)
	assert.Equal(t, 1, body.Error.InUse)
	assert.Equal(t, expireAt, body.Error.ExpireAt)
	assert.NotEmpty(t, body.Error.Message)

	members, membersErr := server.ZMembers(concurrency.RedisKey(userId))
	require.NoError(t, membersErr)
	assert.Equal(t, []string{"r:held"}, members, "the rejected request must not leak a slot")
}

// TestConcurrencyGuardReleasesSlotAfterNormalResponse pins the deferred release
// on the happy path: the next request of a limit=1 user still gets through.
func TestConcurrencyGuardReleasesSlotAfterNormalResponse(t *testing.T) {
	server := useConcurrencyGuardRedis(t)
	const userId = 9202
	useConcurrencyGuardDB(t, userId, 1, common.GetTimestamp()+3600)

	engine := newConcurrencyGuardEngine(userId, func(c *gin.Context) { c.Status(http.StatusNoContent) })

	for attempt := 1; attempt <= 2; attempt++ {
		recorder := performConcurrencyGuardRequest(engine, "/v1/inference")
		require.Equal(t, http.StatusNoContent, recorder.Code, "attempt %d: %s", attempt, recorder.Body.String())

		inUse, err := concurrency.InUse(userId)
		require.NoError(t, err)
		assert.Zero(t, inUse, "attempt %d must leave no slot behind", attempt)
		assert.Empty(t, mustMembers(t, server, userId), "attempt %d must return its slot", attempt)
	}
}

// TestConcurrencyGuardReleasesSlotOnPanic pins design D4: a panicking handler
// still returns its slot, because the release is deferred before c.Next().
func TestConcurrencyGuardReleasesSlotOnPanic(t *testing.T) {
	useConcurrencyGuardRedis(t)
	const userId = 9203
	useConcurrencyGuardDB(t, userId, 1, common.GetTimestamp()+3600)

	engine := newConcurrencyGuardEngine(userId, func(c *gin.Context) {
		panic("relay exploded")
	})

	recorder := performConcurrencyGuardRequest(engine, "/v1/inference")

	assert.Equal(t, http.StatusInternalServerError, recorder.Code, "gin.Recovery must turn the panic into a 500")
	inUse, err := concurrency.InUse(userId)
	require.NoError(t, err)
	assert.Zero(t, inUse, "a panic must not leak the concurrency slot")

	followUp := performConcurrencyGuardRequest(newConcurrencyGuardEngine(userId, func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	}), "/v1/inference")
	assert.Equal(t, http.StatusNoContent, followUp.Code, "the slot must be reusable after the panic")
}

// TestConcurrencyGuardLeavesRedisUntouchedWithoutPlan pins the "no day pass,
// zero overhead" rule at the middleware layer.
func TestConcurrencyGuardLeavesRedisUntouchedWithoutPlan(t *testing.T) {
	server := useConcurrencyGuardRedis(t)
	const userId = 9204
	useConcurrencyGuardDB(t, userId, 0, 0)

	engine := newConcurrencyGuardEngine(userId, func(c *gin.Context) { c.Status(http.StatusNoContent) })

	for attempt := 1; attempt <= 3; attempt++ {
		recorder := performConcurrencyGuardRequest(engine, "/v1/inference")
		require.Equal(t, http.StatusNoContent, recorder.Code, "attempt %d: %s", attempt, recorder.Body.String())
	}

	assert.False(t, server.Exists(concurrency.RedisKey(userId)),
		"a user without a concurrency plan must not create %s", concurrency.RedisKey(userId))
}

// TestConcurrencyGuardFailsOpenWhenRedisIsDown pins D7 at the middleware layer:
// an unreachable Redis must let the request through, not answer 429 or 500.
func TestConcurrencyGuardFailsOpenWhenRedisIsDown(t *testing.T) {
	useConcurrencyGuardRedis(t)
	const userId = 9205
	useConcurrencyGuardDB(t, userId, 1, common.GetTimestamp()+3600)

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

	handlerCalls := 0
	engine := newConcurrencyGuardEngine(userId, func(c *gin.Context) {
		handlerCalls++
		c.Status(http.StatusNoContent)
	})

	recorder := performConcurrencyGuardRequest(engine, "/v1/inference")

	assert.Equal(t, http.StatusNoContent, recorder.Code, "a Redis outage must fail open")
	assert.Equal(t, 1, handlerCalls)
}

func mustMembers(t *testing.T, server *miniredis.Miniredis, userId int) []string {
	t.Helper()
	key := concurrency.RedisKey(userId)
	if !server.Exists(key) {
		return nil
	}
	members, err := server.ZMembers(key)
	require.NoError(t, err)
	return members
}

// TestConcurrencyGuardKeyOutlivesSlotDeadline pins the key TTL rule: while a
// slot is held, the pool key must expire later than that slot's deadline, so a
// slot disappears through its score and never through the key vanishing early.
func TestConcurrencyGuardKeyOutlivesSlotDeadline(t *testing.T) {
	server := useConcurrencyGuardRedis(t)
	const userId = 9206
	useConcurrencyGuardDB(t, userId, 5, common.GetTimestamp()+3600)

	var observedTTL time.Duration
	var observedMembers []string
	engine := newConcurrencyGuardEngine(userId, func(c *gin.Context) {
		// Inspect the pool while the guard still holds the slot.
		observedTTL = server.TTL(concurrency.RedisKey(userId))
		observedMembers = mustMembers(t, server, userId)
		c.Status(http.StatusNoContent)
	})

	require.Equal(t, http.StatusNoContent, performConcurrencyGuardRequest(engine, "/v1/inference").Code)
	require.Len(t, observedMembers, 1, "the request must hold exactly one slot while running")
	assert.Greater(t, observedTTL, time.Duration(concurrency.SlotTTL(concurrency.SlotKindTask))*time.Second)
}
