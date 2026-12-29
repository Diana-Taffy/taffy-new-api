package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// TestUserConcurrencyQuotaQuery pins the SQL behind GetUserConcurrencyQuota:
// only active, unexpired subscriptions of concurrency plans count, the limit is
// their SUM and expire_at is the earliest end_time (docs/system_design.md D5).
func TestUserConcurrencyQuotaQuery(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	previousDB := DB
	DB = db
	t.Cleanup(func() { DB = previousDB })
	if err := DB.AutoMigrate(&SubscriptionPlan{}, &UserSubscription{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	now := common.GetTimestamp()
	dayPass := SubscriptionPlan{Title: "day-pass", DurationUnit: SubscriptionDurationDay, DurationValue: 3, MaxConcurrency: 2}
	if err := DB.Create(&dayPass).Error; err != nil {
		t.Fatalf("create concurrency plan: %v", err)
	}
	plain := SubscriptionPlan{Title: "plain", DurationUnit: SubscriptionDurationMonth, DurationValue: 1}
	if err := DB.Create(&plain).Error; err != nil {
		t.Fatalf("create plain plan: %v", err)
	}
	subscriptions := []UserSubscription{
		{UserId: 1, PlanId: dayPass.Id, EndTime: now + 100, Status: "active"},
		{UserId: 1, PlanId: dayPass.Id, EndTime: now + 50, Status: "active"},
		{UserId: 1, PlanId: dayPass.Id, EndTime: now - 50, Status: "active"}, // expired
		{UserId: 1, PlanId: plain.Id, EndTime: now + 1000, Status: "active"}, // not a concurrency plan
		{UserId: 1, PlanId: dayPass.Id, EndTime: now + 100, Status: "cancelled"},
	}
	for i := range subscriptions {
		if err := DB.Create(&subscriptions[i]).Error; err != nil {
			t.Fatalf("create subscription %d: %v", i, err)
		}
	}

	quota, err := loadUserConcurrencyQuota(1, now)
	if err != nil {
		t.Fatalf("load quota: %v", err)
	}
	if quota.Limit != 4 {
		t.Fatalf("limit = %d, want 4", quota.Limit)
	}
	if quota.ExpireAt != now+50 {
		t.Fatalf("expire_at = %d, want %d", quota.ExpireAt, now+50)
	}

	withoutPlan, err := loadUserConcurrencyQuota(2, now)
	if err != nil {
		t.Fatalf("load quota of a user without subscriptions: %v", err)
	}
	if withoutPlan.Limit != 0 || withoutPlan.ExpireAt != 0 {
		t.Fatalf("quota of a user without subscriptions = %+v, want zero", withoutPlan)
	}

	active, err := CountActiveUserSubscriptionsByPlan(1, dayPass.Id, now)
	if err != nil {
		t.Fatalf("count active subscriptions: %v", err)
	}
	if active != 2 {
		t.Fatalf("active instances = %d, want 2", active)
	}
}

// TestCountUserPurchasesForPlanTx pins the split purchase-limit semantics: a
// concurrency plan counts its still valid instances, a plain plan keeps the
// historical cumulative count.
func TestCountUserPurchasesForPlanTx(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	previousDB := DB
	DB = db
	t.Cleanup(func() { DB = previousDB })
	if err := DB.AutoMigrate(&SubscriptionPlan{}, &UserSubscription{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	now := common.GetTimestamp()
	concurrencyPlan := SubscriptionPlan{Id: 11, Title: "day-pass", MaxConcurrency: 1}
	plainPlan := SubscriptionPlan{Id: 12, Title: "plain"}
	subscriptions := []UserSubscription{
		{UserId: 3, PlanId: concurrencyPlan.Id, EndTime: now + 60, Status: "active"},
		{UserId: 3, PlanId: concurrencyPlan.Id, EndTime: now - 60, Status: "expired"},
		{UserId: 3, PlanId: plainPlan.Id, EndTime: now - 60, Status: "expired"},
	}
	for i := range subscriptions {
		if err := DB.Create(&subscriptions[i]).Error; err != nil {
			t.Fatalf("create subscription %d: %v", i, err)
		}
	}

	count, err := countUserPurchasesForPlanTx(DB, 3, &concurrencyPlan, now)
	if err != nil {
		t.Fatalf("count concurrency plan purchases: %v", err)
	}
	if count != 1 {
		t.Fatalf("concurrency plan purchases = %d, want 1", count)
	}

	count, err = countUserPurchasesForPlanTx(DB, 3, &plainPlan, now)
	if err != nil {
		t.Fatalf("count plain plan purchases: %v", err)
	}
	if count != 1 {
		t.Fatalf("plain plan purchases = %d, want 1 (historical)", count)
	}
}
