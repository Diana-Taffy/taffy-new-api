package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/concurrency"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestVideoRouterMountsConcurrencyGuardOnlyOnSubmitRoutes pins the mount rule of
// docs/system_design.md §2 for the video API: POST /v1/video/generations and
// POST /v1/videos/:video_id/remix consume a slot, while the poll route
// GET /v1/video/generations/:task_id must not (it would otherwise 429 the client
// that is waiting for its own task).
func TestVideoRouterMountsConcurrencyGuardOnlyOnSubmitRoutes(t *testing.T) {
	setupRelayRouterTestDB(t)

	server, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(server.Close)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	require.NoError(t, client.Ping(context.Background()).Err())
	t.Cleanup(func() { _ = client.Close() })
	previousEnabled := common.RedisEnabled
	common.RedisEnabled = true
	common.RDB = client
	t.Cleanup(func() {
		common.RedisEnabled = previousEnabled
		common.RDB = nil
	})

	const (
		userId   = 9301
		// TokenAuth strips the "sk-" prefix before the lookup, so the stored key
	// has no prefix while the client sends one.
	tokenKey = "qaconcurrency"
	)
	require.NoError(t, model.DB.AutoMigrate(&model.SubscriptionPlan{}, &model.UserSubscription{}, &model.Task{}))
	require.NoError(t, model.DB.Create(&model.User{
		Id:       userId,
		Username: "qa-concurrency",
		Role:     common.RoleCommonUser,
		Status:   common.UserStatusEnabled,
		Quota:    1000000,
		Group:    "default",
	}).Error)
	require.NoError(t, model.DB.Create(&model.Token{
		Id:             9301,
		UserId:         userId,
		Key:            tokenKey,
		Status:         common.TokenStatusEnabled,
		ExpiredTime:    -1,
		UnlimitedQuota: true,
		Name:           "qa-concurrency",
	}).Error)

	plan := &model.SubscriptionPlan{
		Title:          "qa-video-pass",
		DurationUnit:   model.SubscriptionDurationDay,
		DurationValue:  1,
		MaxConcurrency: 1,
	}
	require.NoError(t, model.DB.Create(plan).Error)
	require.NoError(t, model.DB.Create(&model.UserSubscription{
		UserId:    userId,
		PlanId:    plan.Id,
		StartTime: common.GetTimestamp(),
		EndTime:   common.GetTimestamp() + 3600,
		Status:    "active",
	}).Error)
	model.InvalidateUserConcurrencyQuota(userId)

	// limit=1 with the single slot already taken by an in-flight request.
	held, acquireErr := concurrency.Acquire(userId, 1, concurrency.SlotKindHTTP, concurrency.MemberRequestSuffix("held"))
	require.NoError(t, acquireErr)
	require.True(t, held.Allowed)

	engine := gin.New()
	SetVideoRouter(engine)
	SetTaskPluginProtocolRouter(engine)

	call := func(method string, path string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(method, path, nil)
		request.Header.Set("Authorization", "Bearer sk-"+tokenKey)
		engine.ServeHTTP(recorder, request)
		return recorder
	}

	poll := call(http.MethodGet, "/v1/video/generations/task_qa_unknown")
	assert.NotEqual(t, http.StatusTooManyRequests, poll.Code,
		"GET /v1/video/generations/:task_id is a poll and must never be counted, body=%s", poll.Body.String())

	inUse, countErr := concurrency.InUse(userId)
	require.NoError(t, countErr)
	assert.Equal(t, 1, inUse, "polling must not add a slot")

	submitVideo := call(http.MethodPost, "/v1/video/generations")
	assert.Equal(t, http.StatusTooManyRequests, submitVideo.Code,
		"POST /v1/video/generations must be guarded, body=%s", submitVideo.Body.String())
	assert.Contains(t, submitVideo.Body.String(), "concurrency_limit_exceeded")

	remix := call(http.MethodPost, "/v1/videos/video_qa_1/remix")
	assert.Equal(t, http.StatusTooManyRequests, remix.Code,
		"POST /v1/videos/:video_id/remix must be guarded, body=%s", remix.Body.String())
	assert.Contains(t, remix.Body.String(), "concurrency_limit_exceeded")
}
