// Package concurrency stores the per-user concurrency slots of the day-pass
// (subscription) plans. An in-flight HTTP inference request and a running
// generation task share one pool, kept in a Redis sorted set:
//
//	KEY     new-api:concurrency:v1:u:<userId>     (ZSET)
//	MEMBER  r:<requestId>   HTTP request in flight
//	        t:<taskId>      running generation task
//	SCORE   deadline (unix seconds) = now + slotTTL
//
// Every mutation is a single Lua script, so "drop expired slots", "decide" and
// "claim" are atomic. The score itself is the crash-recovery mechanism: a slot
// that nobody released (panic, OOM, stuck upstream) is dropped by the next
// ZREMRANGEBYSCORE -inf now, which is also the maximum-slot-lifetime guarantee.
//
// This package is a leaf: it depends on common only, so model, service and
// middleware can all use it without an import cycle.
package concurrency

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
)

const (
	// redisKeyPrefix is versioned so a future semantic change can ship a new
	// generation of keys without touching the old ones.
	redisKeyPrefix = "new-api:concurrency:v1:u"

	envGuardEnabled = "CONCURRENCY_GUARD_ENABLED"
	envHTTPSlotTTL  = "CONCURRENCY_HTTP_SLOT_TTL"
	envTaskSlotTTL  = "CONCURRENCY_TASK_SLOT_TTL"

	defaultHTTPSlotTTL = 1800 // 30 minutes: upper bound for one SSE response
	defaultTaskSlotTTL = 7200 // 2 hours: upper bound for one generation task

	memberRequestPrefix = "r:"
	memberTaskPrefix    = "t:"

	// redisOpTimeout bounds every Redis round trip so a degraded Redis never
	// blocks a relay request; the caller fails open on error.
	redisOpTimeout = 2 * time.Second
)

// acquireScript claims a slot for member ARGV[4] without counting twice when
// the same member retries.
//
// KEYS[1]=key ARGV: 1=limit 2=now 3=deadline 4=member 5=keyTTL
// Returns {allowed(0|1), inUse}.
const acquireScript = `
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', ARGV[2])
if redis.call('ZSCORE', KEYS[1], ARGV[4]) then
  redis.call('ZADD', KEYS[1], ARGV[3], ARGV[4])
  redis.call('EXPIRE', KEYS[1], ARGV[5])
  return {1, redis.call('ZCARD', KEYS[1])}
end
local n = redis.call('ZCARD', KEYS[1])
if n >= tonumber(ARGV[1]) then
  redis.call('EXPIRE', KEYS[1], ARGV[5])
  return {0, n}
end
redis.call('ZADD', KEYS[1], ARGV[3], ARGV[4])
redis.call('EXPIRE', KEYS[1], ARGV[5])
return {1, n + 1}
`

// releaseScript drops a member. Idempotent: releasing an absent member is a
// no-op, so every terminal path may release unconditionally.
//
// KEYS[1]=key ARGV: 1=member
// Returns the ZREM result (1 = removed, 0 = already gone).
const releaseScript = `
return redis.call('ZREM', KEYS[1], ARGV[1])
`

// transferScript moves a slot from one member to another without changing the
// count. A missing source returns -1 and never inserts a member, which makes
// the transfer a no-op for users without a quota, for requests that never took
// a slot, and for Redis being unavailable.
//
// Expired members are dropped first so an expired source can never be
// resurrected as a fresh slot.
//
// KEYS[1]=key ARGV: 1=now 2=from 3=to 4=deadline 5=keyTTL
// Returns the new count, or -1 when the source member was absent.
const transferScript = `
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', ARGV[1])
if not redis.call('ZSCORE', KEYS[1], ARGV[2]) then return -1 end
redis.call('ZADD', KEYS[1], ARGV[4], ARGV[3])
redis.call('ZREM', KEYS[1], ARGV[2])
redis.call('EXPIRE', KEYS[1], ARGV[5])
return redis.call('ZCARD', KEYS[1])
`

// countScript returns the number of live slots.
//
// KEYS[1]=key ARGV: 1=now
const countScript = `
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', ARGV[1])
return redis.call('ZCARD', KEYS[1])
`

// SlotKind tells the store which slot lifetime a claim or a transfer uses.
type SlotKind string

const (
	// SlotKindHTTP is an in-flight HTTP inference request.
	SlotKindHTTP SlotKind = "http"
	// SlotKindTask is a persisted generation task that has not reached a
	// terminal status yet.
	SlotKindTask SlotKind = "task"
)

// AcquireResult is the outcome of one claim attempt.
type AcquireResult struct {
	Allowed bool
	InUse   int
}

// Enabled reports whether the guard may touch Redis at all. It is false when
// the deployment has no Redis (the feature degrades to "unlimited") or when
// CONCURRENCY_GUARD_ENABLED=false (the rollback switch).
func Enabled() bool {
	if common.RDB == nil || !common.RedisEnabled {
		return false
	}
	return common.GetEnvOrDefaultBool(envGuardEnabled, true)
}

// MemberRequestSuffix builds the slot member for an in-flight request.
func MemberRequestSuffix(requestId string) string {
	return memberRequestPrefix + requestId
}

// MemberTaskSuffix builds the slot member for a generation task.
func MemberTaskSuffix(taskId string) string {
	return memberTaskPrefix + taskId
}

// RedisKey builds the slot pool key of a user.
func RedisKey(userId int) string {
	return fmt.Sprintf("%s:%d", redisKeyPrefix, userId)
}

// SlotTTL returns the maximum lifetime of one slot of the given kind.
func SlotTTL(kind SlotKind) int {
	if kind == SlotKindTask {
		return envSeconds(envTaskSlotTTL, defaultTaskSlotTTL)
	}
	return envSeconds(envHTTPSlotTTL, defaultHTTPSlotTTL)
}

// Acquire claims a slot of the given kind for member.
//
// It is safe to call again for the same member: an existing member is only
// renewed, never double counted. That keeps retries and duplicated middleware
// mounts from leaking slots.
func Acquire(userId int, limit int, kind SlotKind, member string) (AcquireResult, error) {
	if userId <= 0 {
		return AcquireResult{}, fmt.Errorf("invalid user id %d", userId)
	}
	if member == "" {
		return AcquireResult{}, fmt.Errorf("empty concurrency member")
	}
	if limit <= 0 {
		return AcquireResult{}, fmt.Errorf("invalid concurrency limit %d", limit)
	}
	now := time.Now().Unix()
	deadline := now + int64(SlotTTL(kind))

	values, err := evalInts(acquireScript, RedisKey(userId), limit, now, deadline, member, KeyTTL())
	if err != nil {
		return AcquireResult{}, err
	}
	if len(values) != 2 {
		return AcquireResult{}, fmt.Errorf("unexpected acquire reply length %d", len(values))
	}
	return AcquireResult{Allowed: values[0] == 1, InUse: int(values[1])}, nil
}

// Release drops member from the user's pool. It is idempotent and therefore
// safe to call from a defer, from a terminal-status hook and from the batch
// failure paths of the polling worker.
//
// It is a no-op when Redis is unavailable: releasing is best effort, so a
// deployment without Redis must not log an error for every finished task.
func Release(userId int, member string) error {
	if userId <= 0 || member == "" {
		return nil
	}
	if common.RDB == nil || !common.RedisEnabled {
		return nil
	}
	_, err := evalInt(releaseScript, RedisKey(userId), member)
	return err
}

// Transfer moves the slot held by fromMember to toMember without changing the
// count. It reports false (and inserts nothing) when fromMember holds no slot,
// which is the normal outcome for users without a concurrency plan, for
// requests that never acquired a slot and for an already expired source.
func Transfer(userId int, fromMember, toMember string, kind SlotKind) (bool, error) {
	if userId <= 0 || fromMember == "" || toMember == "" {
		return false, nil
	}
	now := time.Now().Unix()
	deadline := now + int64(SlotTTL(kind))
	count, err := evalInt(transferScript, RedisKey(userId), now, fromMember, toMember, deadline, KeyTTL())
	if err != nil {
		return false, err
	}
	return count >= 0, nil
}

// InUse returns the number of live slots of a user, dropping expired ones.
func InUse(userId int) (int, error) {
	if userId <= 0 {
		return 0, fmt.Errorf("invalid user id %d", userId)
	}
	count, err := evalInt(countScript, RedisKey(userId), time.Now().Unix())
	if err != nil {
		return 0, err
	}
	return int(count), nil
}

// KeyTTL is the TTL applied to the pool key. It is always longer than any
// member deadline, so members expire through their score, not through the key
// disappearing. A key that does expire early only makes the count lower, which
// is the fail-open direction.
func KeyTTL() int {
	httpTTL := envSeconds(envHTTPSlotTTL, defaultHTTPSlotTTL)
	taskTTL := envSeconds(envTaskSlotTTL, defaultTaskSlotTTL)
	if taskTTL > httpTTL {
		return taskTTL * 2
	}
	return httpTTL * 2
}

func envSeconds(name string, defaultValue int) int {
	value := common.GetEnvOrDefault(name, defaultValue)
	if value <= 0 {
		return defaultValue
	}
	return value
}

// evalInt runs one script that returns a single integer.
func evalInt(script string, key string, args ...any) (int64, error) {
	if common.RDB == nil {
		return 0, fmt.Errorf("redis client is not initialized")
	}
	ctx, cancel := context.WithTimeout(context.Background(), redisOpTimeout)
	defer cancel()
	return common.RDB.Eval(ctx, script, []string{key}, args...).Int64()
}

// evalInts runs one script that returns a flat array of integers and converts
// every element to int64.
func evalInts(script string, key string, args ...any) ([]int64, error) {
	if common.RDB == nil {
		return nil, fmt.Errorf("redis client is not initialized")
	}
	ctx, cancel := context.WithTimeout(context.Background(), redisOpTimeout)
	defer cancel()

	values, err := common.RDB.Eval(ctx, script, []string{key}, args...).Slice()
	if err != nil {
		return nil, err
	}
	converted := make([]int64, 0, len(values))
	for _, value := range values {
		number, err := replyInt(value)
		if err != nil {
			return nil, err
		}
		converted = append(converted, number)
	}
	return converted, nil
}

// replyInt normalizes the integer-ish reply shapes of go-redis.
func replyInt(value any) (int64, error) {
	switch typed := value.(type) {
	case int64:
		return typed, nil
	case int:
		return int64(typed), nil
	case string:
		return strconv.ParseInt(typed, 10, 64)
	case []byte:
		return strconv.ParseInt(string(typed), 10, 64)
	default:
		return 0, fmt.Errorf("unexpected redis integer reply type %T", value)
	}
}
