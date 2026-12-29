package model

import (
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// prepareSubscriptionGroupScopeDB clears the shared sqlite state and warms up
// the tables this suite needs. The pre-consume idempotency table is not part of
// the global TestMain migration, so it is created here.
func prepareSubscriptionGroupScopeDB(t *testing.T) {
	t.Helper()
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&SubscriptionPreConsumeRecord{}))
	require.NoError(t, DB.Exec("DELETE FROM subscription_pre_consume_records").Error)
	// The plan cache is process wide; drop stale entries from other tests that
	// reused the same plan ids.
	require.NoError(t, PurgeSubscriptionPlanCache())
}

func seedSubscriptionGroupScopePlan(t *testing.T, plan *SubscriptionPlan) *SubscriptionPlan {
	t.Helper()
	require.NoError(t, DB.Create(plan).Error)
	InvalidateSubscriptionPlanCache(plan.Id)
	return plan
}

func seedSubscriptionGroupScopeUser(t *testing.T, id int, username string, group string) *User {
	t.Helper()
	user := &User{
		Id:          id,
		Username:    username,
		Password:    "unused-password-hash",
		Role:        common.RoleCommonUser,
		Status:      common.UserStatusEnabled,
		Group:       group,
		AuthVersion: 1,
		// aff_code carries a unique index; keep one per seeded user.
		AffCode: "groupscope" + strconv.Itoa(id),
	}
	require.NoError(t, DB.Create(user).Error)
	return user
}

// buySubscriptionGroupScopePlan goes through the real purchase path so the
// upgrade_group snapshot is written by production code.
func buySubscriptionGroupScopePlan(t *testing.T, userId int, plan *SubscriptionPlan) *UserSubscription {
	t.Helper()
	sub, err := CreateUserSubscriptionFromPlanTx(DB, userId, plan, "test")
	require.NoError(t, err)
	require.NotNil(t, sub)
	return sub
}

func loadSubscriptionGroupScopeSub(t *testing.T, id int) UserSubscription {
	t.Helper()
	var sub UserSubscription
	require.NoError(t, DB.Where("id = ?", id).First(&sub).Error)
	return sub
}

func TestPlanCoversGroup(t *testing.T) {
	cases := []struct {
		name         string
		upgradeGroup string
		usingGroup   string
		want         bool
	}{
		{name: "subscription without group covers every group", upgradeGroup: "", usingGroup: "default", want: true},
		{name: "subscription without group covers empty request group", upgradeGroup: "", usingGroup: "", want: true},
		{name: "same group is covered", upgradeGroup: "pro", usingGroup: "pro", want: true},
		{name: "other group is not covered", upgradeGroup: "pro", usingGroup: "default", want: false},
		{name: "another other group is not covered", upgradeGroup: "pro", usingGroup: "svip", want: false},
		{name: "leading and trailing spaces on subscription group", upgradeGroup: "  pro  ", usingGroup: "pro", want: true},
		{name: "leading and trailing spaces on request group", upgradeGroup: "pro", usingGroup: "\tpro ", want: true},
		{name: "blank subscription group covers everything", upgradeGroup: "   ", usingGroup: "default", want: true},
		{name: "empty request group falls back to legacy behaviour", upgradeGroup: "pro", usingGroup: "", want: true},
		{name: "blank request group falls back to legacy behaviour", upgradeGroup: "pro", usingGroup: "  ", want: true},
		{name: "group match is case sensitive", upgradeGroup: "Pro", usingGroup: "pro", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, PlanCoversGroup(tc.upgradeGroup, tc.usingGroup))
		})
	}
}

// TestPreConsumeUserSubscriptionScopesDayPassToItsUpgradeGroup verifies that a
// day pass (purchase-time snapshot upgrade_group = pro) never pays for a request
// routed to another group, while a plain subscription keeps covering every group.
func TestPreConsumeUserSubscriptionScopesDayPassToItsUpgradeGroup(t *testing.T) {
	prepareSubscriptionGroupScopeDB(t)
	seedSubscriptionGroupScopeUser(t, 301, "group-scope-user-301", "default")

	dayPass := seedSubscriptionGroupScopePlan(t, &SubscriptionPlan{
		Id:             9501,
		Title:          "破甲天卡",
		DurationUnit:   SubscriptionDurationDay,
		DurationValue:  1,
		TotalAmount:    0, // unlimited
		MaxConcurrency: 3,
		UpgradeGroup:   "pro",
		Enabled:        true,
	})
	normalPlan := seedSubscriptionGroupScopePlan(t, &SubscriptionPlan{
		Id:            9502,
		Title:         "普通月包",
		DurationUnit:  SubscriptionDurationMonth,
		DurationValue: 1,
		TotalAmount:   1000,
		UpgradeGroup:  "",
		Enabled:       true,
	})

	// Buying writes the snapshot: the day pass captures "pro", the plain plan "".
	dayPassSub := buySubscriptionGroupScopePlan(t, 301, dayPass)
	require.Equal(t, "pro", dayPassSub.UpgradeGroup)
	normalSub := buySubscriptionGroupScopePlan(t, 301, normalPlan)
	require.Equal(t, "", normalSub.UpgradeGroup)

	// The day pass ends earlier, so it sorts first (end_time asc) and would be
	// consumed first if the group filter were missing.
	require.Less(t, dayPassSub.EndTime, normalSub.EndTime)

	// 1) Requesting the non-covered group must not touch the day pass.
	res, err := PreConsumeUserSubscription("req-group-scope-default", 301, "gpt-4o", 0, 10, "default")
	require.NoError(t, err)
	require.NotNil(t, res)
	assert.Equal(t, normalSub.Id, res.UserSubscriptionId)
	assert.EqualValues(t, 0, loadSubscriptionGroupScopeSub(t, dayPassSub.Id).AmountUsed)
	assert.EqualValues(t, 10, loadSubscriptionGroupScopeSub(t, normalSub.Id).AmountUsed)

	// 2) Requesting the covered group hits the day pass.
	res, err = PreConsumeUserSubscription("req-group-scope-pro", 301, "gpt-4o", 0, 10, "pro")
	require.NoError(t, err)
	require.NotNil(t, res)
	assert.Equal(t, dayPassSub.Id, res.UserSubscriptionId)
	assert.EqualValues(t, 10, loadSubscriptionGroupScopeSub(t, dayPassSub.Id).AmountUsed)
	assert.EqualValues(t, 10, loadSubscriptionGroupScopeSub(t, normalSub.Id).AmountUsed)

	// 3) An unknown (empty) request group keeps the legacy "any subscription"
	// behaviour: the day pass is still eligible.
	res, err = PreConsumeUserSubscription("req-group-scope-empty", 301, "gpt-4o", 0, 10, "")
	require.NoError(t, err)
	require.NotNil(t, res)
	assert.Equal(t, dayPassSub.Id, res.UserSubscriptionId)
	assert.EqualValues(t, 20, loadSubscriptionGroupScopeSub(t, dayPassSub.Id).AmountUsed)
}

// TestPreConsumeUserSubscriptionWithoutGroupMatchFallsBackToWallet verifies the
// "day pass only" user gets the no-active-subscription error for other groups,
// so the caller (BillingSession) falls back to the wallet.
func TestPreConsumeUserSubscriptionWithoutGroupMatchFallsBackToWallet(t *testing.T) {
	prepareSubscriptionGroupScopeDB(t)
	seedSubscriptionGroupScopeUser(t, 302, "group-scope-user-302", "default")

	dayPass := seedSubscriptionGroupScopePlan(t, &SubscriptionPlan{
		Id:             9511,
		Title:          "破甲天卡",
		DurationUnit:   SubscriptionDurationDay,
		DurationValue:  1,
		TotalAmount:    0,
		MaxConcurrency: 3,
		UpgradeGroup:   "pro",
		Enabled:        true,
	})
	dayPassSub := buySubscriptionGroupScopePlan(t, 302, dayPass)
	require.Equal(t, "pro", dayPassSub.UpgradeGroup)

	_, err := PreConsumeUserSubscription("req-group-scope-miss", 302, "gpt-4o", 0, 10, "default")
	require.Error(t, err)
	// The caller matches this message to fall back to the wallet.
	assert.Contains(t, err.Error(), "no active subscription")
	assert.EqualValues(t, 0, loadSubscriptionGroupScopeSub(t, dayPassSub.Id).AmountUsed)

	var recordCount int64
	require.NoError(t, DB.Model(&SubscriptionPreConsumeRecord{}).
		Where("request_id = ?", "req-group-scope-miss").
		Count(&recordCount).Error)
	assert.Zero(t, recordCount)

	// The covered group still works for the very same request shape.
	res, err := PreConsumeUserSubscription("req-group-scope-hit", 302, "gpt-4o", 0, 10, "pro")
	require.NoError(t, err)
	require.NotNil(t, res)
	assert.Equal(t, dayPassSub.Id, res.UserSubscriptionId)
	assert.EqualValues(t, 10, loadSubscriptionGroupScopeSub(t, dayPassSub.Id).AmountUsed)
}

// TestSubscriptionGroupScopeHasActiveUserSubscriptionForGroup covers the
// lightweight existence check, which reads the purchase-time snapshot only.
func TestSubscriptionGroupScopeHasActiveUserSubscriptionForGroup(t *testing.T) {
	prepareSubscriptionGroupScopeDB(t)
	seedSubscriptionGroupScopeUser(t, 401, "group-scope-user-401", "default")
	seedSubscriptionGroupScopeUser(t, 402, "group-scope-user-402", "default")
	seedSubscriptionGroupScopeUser(t, 403, "group-scope-user-403", "default")

	dayPass := seedSubscriptionGroupScopePlan(t, &SubscriptionPlan{
		Id:             9521,
		Title:          "破甲天卡",
		DurationUnit:   SubscriptionDurationDay,
		DurationValue:  1,
		TotalAmount:    0,
		MaxConcurrency: 3,
		UpgradeGroup:   "pro",
		Enabled:        true,
	})
	normalPlan := seedSubscriptionGroupScopePlan(t, &SubscriptionPlan{
		Id:            9522,
		Title:         "普通月包",
		DurationUnit:  SubscriptionDurationMonth,
		DurationValue: 1,
		TotalAmount:   1000,
		UpgradeGroup:  "",
		Enabled:       true,
	})

	// User 401 only holds a day pass.
	buySubscriptionGroupScopePlan(t, 401, dayPass)
	// User 402 only holds a plain plan (covers every group).
	buySubscriptionGroupScopePlan(t, 402, normalPlan)
	// User 403 holds an already expired day pass.
	expired := buySubscriptionGroupScopePlan(t, 403, dayPass)
	require.NoError(t, DB.Model(&UserSubscription{}).
		Where("id = ?", expired.Id).
		Update("end_time", GetDBTimestamp()-60).Error)

	covered, err := HasActiveUserSubscriptionForGroup(401, "pro")
	require.NoError(t, err)
	assert.True(t, covered, "day pass must cover its purchase-time group")

	covered, err = HasActiveUserSubscriptionForGroup(401, "default")
	require.NoError(t, err)
	assert.False(t, covered, "day pass must not cover another group")

	covered, err = HasActiveUserSubscriptionForGroup(401, "")
	require.NoError(t, err)
	assert.True(t, covered, "empty request group keeps the legacy behaviour")

	covered, err = HasActiveUserSubscriptionForGroup(402, "default")
	require.NoError(t, err)
	assert.True(t, covered, "subscription without upgrade_group covers every group")

	covered, err = HasActiveUserSubscriptionForGroup(402, "pro")
	require.NoError(t, err)
	assert.True(t, covered, "subscription without upgrade_group also covers other groups")

	covered, err = HasActiveUserSubscriptionForGroup(403, "pro")
	require.NoError(t, err)
	assert.False(t, covered, "expired subscriptions must not cover any group")

	covered, err = HasActiveUserSubscriptionForGroup(404, "pro")
	require.NoError(t, err)
	assert.False(t, covered, "user without subscriptions must not be covered")

	_, err = HasActiveUserSubscriptionForGroup(0, "pro")
	require.Error(t, err)
}

// TestSubscriptionGroupScopeNullUpgradeGroupCoversEveryGroup pins the legacy row
// shape: subscriptions written before upgrade_group existed hold NULL, and NULL
// must behave exactly like an empty snapshot, i.e. cover every group. The
// existence check reads the column through Pluck, which rejects NULL on scan,
// so this also guards the COALESCE in the query.
func TestSubscriptionGroupScopeNullUpgradeGroupCoversEveryGroup(t *testing.T) {
	prepareSubscriptionGroupScopeDB(t)
	seedSubscriptionGroupScopeUser(t, 406, "group-scope-user-406", "default")

	normalPlan := seedSubscriptionGroupScopePlan(t, &SubscriptionPlan{
		Id:            9541,
		Title:         "普通月包",
		DurationUnit:  SubscriptionDurationMonth,
		DurationValue: 1,
		TotalAmount:   1000,
		UpgradeGroup:  "",
		Enabled:       true,
	})
	sub := buySubscriptionGroupScopePlan(t, 406, normalPlan)
	require.NoError(t, DB.Exec("update user_subscriptions set upgrade_group = NULL where id = ?", sub.Id).Error)

	covered, err := HasActiveUserSubscriptionForGroup(406, "pro")
	require.NoError(t, err)
	assert.True(t, covered, "NULL upgrade_group must cover every group")

	covered, err = HasActiveUserSubscriptionForGroup(406, "default")
	require.NoError(t, err)
	assert.True(t, covered, "NULL upgrade_group must cover the user's own group too")

	covered, err = HasActiveUserSubscriptionForGroup(406, "")
	require.NoError(t, err)
	assert.True(t, covered, "the empty request group keeps the legacy behaviour")

	// The pre-consume candidate selection must agree with the existence check.
	res, err := PreConsumeUserSubscription("req-group-scope-null", 406, "gpt-4o", 0, 10, "pro")
	require.NoError(t, err)
	require.NotNil(t, res)
	assert.Equal(t, sub.Id, res.UserSubscriptionId)
}

// TestSubscriptionGroupScopeExistenceCheckIsCaseSensitive guards the reason the
// group comparison moved from SQL to Go: a SQL equality is case insensitive
// under MySQL's default collation, which would answer "covered" for a card that
// PlanCoversGroup (case sensitive) then refuses.
func TestSubscriptionGroupScopeExistenceCheckIsCaseSensitive(t *testing.T) {
	prepareSubscriptionGroupScopeDB(t)
	seedSubscriptionGroupScopeUser(t, 407, "group-scope-user-407", "default")

	mixedCasePlan := seedSubscriptionGroupScopePlan(t, &SubscriptionPlan{
		Id:             9551,
		Title:          "混合大小写天卡",
		DurationUnit:   SubscriptionDurationDay,
		DurationValue:  1,
		TotalAmount:    0,
		MaxConcurrency: 3,
		UpgradeGroup:   "Pro",
		Enabled:        true,
	})
	sub := buySubscriptionGroupScopePlan(t, 407, mixedCasePlan)
	require.Equal(t, "Pro", sub.UpgradeGroup)

	covered, err := HasActiveUserSubscriptionForGroup(407, "Pro")
	require.NoError(t, err)
	assert.True(t, covered, "the exact snapshot group is covered")

	covered, err = HasActiveUserSubscriptionForGroup(407, "pro")
	require.NoError(t, err)
	assert.False(t, covered, "a differently cased group must not be covered")

	// The existence check and the pre-consume path must give the same answer.
	_, err = PreConsumeUserSubscription("req-group-scope-case", 407, "gpt-4o", 0, 10, "pro")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no active subscription")
}

// TestSubscriptionGroupScopeFollowsPurchaseSnapshotAfterPlanRescope pins the
// rule that the coverage scope is the snapshot taken at purchase time: an
// operator re-scoping the plan afterwards must not move the existing card.
func TestSubscriptionGroupScopeFollowsPurchaseSnapshotAfterPlanRescope(t *testing.T) {
	prepareSubscriptionGroupScopeDB(t)
	seedSubscriptionGroupScopeUser(t, 405, "group-scope-user-405", "default")

	dayPass := seedSubscriptionGroupScopePlan(t, &SubscriptionPlan{
		Id:             9531,
		Title:          "破甲天卡",
		DurationUnit:   SubscriptionDurationDay,
		DurationValue:  1,
		TotalAmount:    0,
		MaxConcurrency: 3,
		UpgradeGroup:   "pro",
		Enabled:        true,
	})
	// Snapshot written at purchase time.
	dayPassSub := buySubscriptionGroupScopePlan(t, 405, dayPass)
	require.Equal(t, "pro", dayPassSub.UpgradeGroup)

	// Operator re-scopes the plan to another group afterwards.
	require.NoError(t, DB.Model(&SubscriptionPlan{}).
		Where("id = ?", dayPass.Id).
		Update("upgrade_group", "svip").Error)
	InvalidateSubscriptionPlanCache(dayPass.Id)

	// The already sold card keeps covering the group it granted.
	covered, err := HasActiveUserSubscriptionForGroup(405, "pro")
	require.NoError(t, err)
	assert.True(t, covered, "old subscription keeps covering its purchase-time group")

	covered, err = HasActiveUserSubscriptionForGroup(405, "svip")
	require.NoError(t, err)
	assert.False(t, covered, "old subscription must not follow the re-scoped plan")

	// Same rule for the pre-consume candidate selection.
	res, err := PreConsumeUserSubscription("req-group-scope-snapshot-pro", 405, "gpt-4o", 0, 10, "pro")
	require.NoError(t, err)
	require.NotNil(t, res)
	assert.Equal(t, dayPassSub.Id, res.UserSubscriptionId)

	_, err = PreConsumeUserSubscription("req-group-scope-snapshot-svip", 405, "gpt-4o", 0, 10, "svip")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no active subscription")
	assert.EqualValues(t, 10, loadSubscriptionGroupScopeSub(t, dayPassSub.Id).AmountUsed)
}
