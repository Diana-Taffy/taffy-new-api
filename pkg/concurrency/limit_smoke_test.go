package concurrency

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"
)

// newTestStore points common.RDB at a fresh miniredis instance.
func newTestStore(t *testing.T) *miniredis.Miniredis {
	t.Helper()
	server, err := miniredis.Run()
	if err != nil {
		t.Fatalf("start miniredis: %v", err)
	}
	previousRDB := common.RDB
	previousEnabled := common.RedisEnabled
	common.RDB = redis.NewClient(&redis.Options{Addr: server.Addr()})
	common.RedisEnabled = true
	t.Cleanup(func() {
		_ = common.RDB.Close()
		common.RDB = previousRDB
		common.RedisEnabled = previousEnabled
		server.Close()
	})
	return server
}

// TestSlotStoreLuaContract covers the Lua contract shared by every caller:
// claim, renew the same member, reject an extra member, transfer without
// changing the count, never insert on a missing transfer source, idempotent
// release, and the score/TTL based expiry.
func TestSlotStoreLuaContract(t *testing.T) {
	server := newTestStore(t)
	const userId = 7

	result, err := Acquire(userId, 1, SlotKindHTTP, MemberRequestSuffix("req1"))
	if err != nil || !result.Allowed || result.InUse != 1 {
		t.Fatalf("first acquire = %+v, %v", result, err)
	}
	result, err = Acquire(userId, 1, SlotKindHTTP, MemberRequestSuffix("req1"))
	if err != nil || !result.Allowed || result.InUse != 1 {
		t.Fatalf("re-acquiring the same member must only renew = %+v, %v", result, err)
	}
	result, err = Acquire(userId, 1, SlotKindHTTP, MemberRequestSuffix("req2"))
	if err != nil || result.Allowed || result.InUse != 1 {
		t.Fatalf("a second member must be rejected at limit 1 = %+v, %v", result, err)
	}

	transferred, err := Transfer(userId, MemberRequestSuffix("req1"), MemberTaskSuffix("task1"), SlotKindTask)
	if err != nil || !transferred {
		t.Fatalf("transfer = %v, %v", transferred, err)
	}
	if count, _ := InUse(userId); count != 1 {
		t.Fatalf("transfer must not change the count, got %d", count)
	}

	transferred, err = Transfer(userId, MemberRequestSuffix("absent"), MemberTaskSuffix("task2"), SlotKindTask)
	if err != nil || transferred {
		t.Fatalf("a missing transfer source must be skipped = %v, %v", transferred, err)
	}
	if count, _ := InUse(userId); count != 1 {
		t.Fatalf("a missing transfer source must not insert, got %d", count)
	}

	if err := Release(userId, MemberTaskSuffix("task1")); err != nil {
		t.Fatalf("release: %v", err)
	}
	if err := Release(userId, MemberTaskSuffix("task1")); err != nil {
		t.Fatalf("release must be idempotent: %v", err)
	}
	if count, _ := InUse(userId); count != 0 {
		t.Fatalf("count after release = %d", count)
	}

	// A stale score is dropped by the next operation ("-inf now").
	if _, err := Acquire(userId, 5, SlotKindHTTP, MemberRequestSuffix("req3")); err != nil {
		t.Fatalf("acquire: %v", err)
	}
	if _, err := server.ZAdd(RedisKey(userId), float64(time.Now().Unix()-60), MemberRequestSuffix("stale")); err != nil {
		t.Fatalf("seed a stale member: %v", err)
	}
	if count, _ := InUse(userId); count != 1 {
		t.Fatalf("the stale member must be dropped, got %d", count)
	}

	// The key TTL outlives every member deadline.
	server.FastForward(5 * time.Hour)
	if count, _ := InUse(userId); count != 0 {
		t.Fatalf("an expired key must drop its slots, got %d", count)
	}
}
