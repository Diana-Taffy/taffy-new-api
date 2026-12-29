package service

import (
	"context"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/concurrency"
	"github.com/gin-gonic/gin"
)

// ConcurrencySlot is one claim taken by an in-flight HTTP request. Callers must
// release it, which is why the quota guard holds it for the whole request.
type ConcurrencySlot struct {
	UserId int
	Member string
	Kind   concurrency.SlotKind
}

// ConcurrencyLimitError is the "definitely over the limit" outcome. It carries
// the numbers the client needs to render a useful message.
type ConcurrencyLimitError struct {
	Limit    int   `json:"limit"`
	InUse    int   `json:"in_use"`
	ExpireAt int64 `json:"expire_at"`
}

// ConcurrencyStatus is the read-only view returned by
// GET /api/subscription/self.
type ConcurrencyStatus struct {
	Limit    int   `json:"limit"`
	InUse    int   `json:"in_use"`
	ExpireAt int64 `json:"expire_at"`
	// Enforced is false when Redis is unavailable or the guard is switched off;
	// in_use is then always 0.
	Enforced bool `json:"enforced"`
}

// AcquireConcurrencySlot claims one slot for the request in c.
//
// It returns a nil slot (and no error) whenever the request must not be
// counted: no authenticated user, no concurrency plan, Redis disabled, the
// guard switched off, or any Redis/model failure (fail-open, see D7). Only a
// confirmed over-limit claim produces a ConcurrencyLimitError.
//
// A user without a concurrency plan never touches Redis.
func AcquireConcurrencySlot(c *gin.Context) (*ConcurrencySlot, *ConcurrencyLimitError) {
	if c == nil {
		return nil, nil
	}
	userId := c.GetInt("id")
	if userId <= 0 {
		return nil, nil
	}
	quota, err := model.GetUserConcurrencyQuota(userId)
	if err != nil {
		logConcurrencyFailOpen("quota_lookup", userId, concurrency.SlotKindHTTP, err)
		return nil, nil
	}
	if quota.Limit <= 0 {
		// Not a concurrency plan: zero overhead, no Redis key.
		return nil, nil
	}
	if !concurrency.Enabled() {
		return nil, nil
	}
	requestId := strings.TrimSpace(c.GetString(common.RequestIdKey))
	if requestId == "" {
		requestId = common.GetUUID()
		c.Set(common.RequestIdKey, requestId)
	}
	member := concurrency.MemberRequestSuffix(requestId)
	result, err := concurrency.Acquire(userId, quota.Limit, concurrency.SlotKindHTTP, member)
	if err != nil {
		logConcurrencyFailOpen("acquire", userId, concurrency.SlotKindHTTP, err)
		return nil, nil
	}
	if !result.Allowed {
		return nil, &ConcurrencyLimitError{
			Limit:    quota.Limit,
			InUse:    result.InUse,
			ExpireAt: quota.ExpireAt,
		}
	}
	return &ConcurrencySlot{UserId: userId, Member: member, Kind: concurrency.SlotKindHTTP}, nil
}

// ReleaseConcurrencySlot returns a slot taken by AcquireConcurrencySlot. It is
// reentrant and must be called from a defer so panics, client disconnects and
// closed SSE streams all give the slot back.
func ReleaseConcurrencySlot(slot *ConcurrencySlot) {
	if slot == nil {
		return
	}
	if err := concurrency.Release(slot.UserId, slot.Member); err != nil {
		logConcurrencyFailOpen("release", slot.UserId, slot.Kind, err)
	}
}

// AttachTaskConcurrencySlot converts the HTTP slot of a submit request into the
// slot of the persisted task, so a submit that becomes a task is counted once
// instead of twice (D3). When the request holds no slot (no concurrency plan,
// Redis disabled) it does nothing: the transfer never inserts a member.
func AttachTaskConcurrencySlot(userId int, requestId string, taskId string) {
	if userId <= 0 || strings.TrimSpace(requestId) == "" || strings.TrimSpace(taskId) == "" {
		return
	}
	if !concurrency.Enabled() {
		return
	}
	from := concurrency.MemberRequestSuffix(strings.TrimSpace(requestId))
	to := concurrency.MemberTaskSuffix(strings.TrimSpace(taskId))
	transferred, err := concurrency.Transfer(userId, from, to, concurrency.SlotKindTask)
	if err != nil {
		logConcurrencyFailOpen("transfer", userId, concurrency.SlotKindTask, err)
		return
	}
	if !transferred {
		// Expected for every user without a concurrency plan (and for a request
		// that never claimed a slot), so it is a debug trace, not a warning.
		// LogDebug formats lazily, hence the raw format and its arguments.
		logger.LogDebug(
			context.Background(),
			"concurrency slot transfer skipped (source missing) user=%d request=%s task=%s",
			userId,
			requestId,
			taskId,
		)
	}
}

// ReleaseTaskConcurrencySlot returns the slot held by a task that reached a
// terminal status. Releasing is a ZREM, so repeated calls are harmless.
func ReleaseTaskConcurrencySlot(task *model.Task) {
	if task == nil || task.UserId <= 0 || strings.TrimSpace(task.TaskID) == "" {
		return
	}
	if err := concurrency.Release(task.UserId, concurrency.MemberTaskSuffix(task.TaskID)); err != nil {
		logConcurrencyFailOpen("release_task", task.UserId, concurrency.SlotKindTask, err)
	}
}

// ReleaseTaskConcurrencySlots releases the slots of several tasks. The polling
// worker uses it on the bulk-failure paths that bypass model.Task's CAS hook.
func ReleaseTaskConcurrencySlots(tasks []*model.Task) {
	for _, task := range tasks {
		ReleaseTaskConcurrencySlot(task)
	}
}

// GetConcurrencyStatus reports the allowance and current usage of a user for
// the self endpoint.
func GetConcurrencyStatus(userId int) ConcurrencyStatus {
	status := ConcurrencyStatus{}
	if userId <= 0 {
		return status
	}
	quota, err := model.GetUserConcurrencyQuota(userId)
	if err != nil {
		logConcurrencyFailOpen("status_lookup", userId, concurrency.SlotKindHTTP, err)
		return status
	}
	status.Limit = quota.Limit
	status.ExpireAt = quota.ExpireAt
	status.Enforced = concurrency.Enabled()
	if quota.Limit <= 0 || !status.Enforced {
		return status
	}
	inUse, err := concurrency.InUse(userId)
	if err != nil {
		logConcurrencyFailOpen("count", userId, concurrency.SlotKindHTTP, err)
		return status
	}
	status.InUse = inUse
	return status
}

// logConcurrencyFailOpen records a degraded concurrency check. Redis failures
// let the request through, so this log line is the only operator signal.
func logConcurrencyFailOpen(stage string, userId int, kind concurrency.SlotKind, err error) {
	common.SysError(common.LogText("concurrency slot %s failed (fail-open) user=%d kind=%s err=%v", stage, userId, kind, err))
}
