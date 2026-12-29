package model

import (
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/cachex"
	"github.com/samber/hot"
)

// concurrencyQuotaCacheNamespace holds the resolved concurrency quota of a
// user, keyed by user id. See docs/system_design.md D6.
const concurrencyQuotaCacheNamespace = "new-api:concurrency_quota:v1"

// envConcurrencyQuotaCacheTTL is the cache TTL hint. The TTL only covers
// missed invalidations; normal writes invalidate synchronously.
const envConcurrencyQuotaCacheTTL = "CONCURRENCY_LIMIT_CACHE_TTL"

const (
	defaultConcurrencyQuotaCacheTTL      = 15
	defaultConcurrencyQuotaCacheCapacity = 10000
)

var (
	concurrencyQuotaCacheOnce sync.Once
	concurrencyQuotaCache     *cachex.HybridCache[UserConcurrencyQuota]
)

// UserConcurrencyQuota is the concurrency allowance a user currently holds.
// Limit is the sum of max_concurrency over the user's active concurrency
// plans; 0 means "not a concurrency plan" and leaves the user unlimited.
type UserConcurrencyQuota struct {
	Limit    int   `json:"limit"`
	ExpireAt int64 `json:"expire_at"`
}

// concurrencyQuotaCacheTTL resolves the cache lifetime in seconds.
func concurrencyQuotaCacheTTL() time.Duration {
	ttlSeconds := common.GetEnvOrDefault(envConcurrencyQuotaCacheTTL, defaultConcurrencyQuotaCacheTTL)
	if ttlSeconds <= 0 {
		ttlSeconds = defaultConcurrencyQuotaCacheTTL
	}
	return time.Duration(ttlSeconds) * time.Second
}

// concurrencyQuotaCacheCapacity resolves the in-process cache capacity used
// when Redis is disabled.
func concurrencyQuotaCacheCapacity() int {
	capacity := common.GetEnvOrDefault("CONCURRENCY_LIMIT_CACHE_CAP", defaultConcurrencyQuotaCacheCapacity)
	if capacity <= 0 {
		capacity = defaultConcurrencyQuotaCacheCapacity
	}
	return capacity
}

func getConcurrencyQuotaCache() *cachex.HybridCache[UserConcurrencyQuota] {
	concurrencyQuotaCacheOnce.Do(func() {
		ttl := concurrencyQuotaCacheTTL()
		concurrencyQuotaCache = cachex.NewHybridCache[UserConcurrencyQuota](cachex.HybridCacheConfig[UserConcurrencyQuota]{
			Namespace: cachex.Namespace(concurrencyQuotaCacheNamespace),
			Redis:     common.RDB,
			RedisEnabled: func() bool {
				return common.RedisEnabled && common.RDB != nil
			},
			RedisCodec: cachex.JSONCodec[UserConcurrencyQuota]{},
			Memory: func() *hot.HotCache[string, UserConcurrencyQuota] {
				return hot.NewHotCache[string, UserConcurrencyQuota](hot.LRU, concurrencyQuotaCacheCapacity()).
					WithTTL(ttl).
					WithJanitor().
					Build()
			},
		})
	})
	return concurrencyQuotaCache
}

func concurrencyQuotaCacheKey(userId int) string {
	if userId <= 0 {
		return ""
	}
	return strconv.Itoa(userId)
}

// GetUserConcurrencyQuota returns the concurrency allowance of a user, reading
// the plan definitions live so an operator price/limit correction applies to
// already sold day passes too (no snapshot column, see D5).
//
// The query walks the existing idx_user_sub_active(user_id, status, end_time)
// index and joins subscription_plans for the current max_concurrency value.
func GetUserConcurrencyQuota(userId int) (UserConcurrencyQuota, error) {
	if userId <= 0 {
		return UserConcurrencyQuota{}, errors.New("invalid user id")
	}
	cache := getConcurrencyQuotaCache()
	key := concurrencyQuotaCacheKey(userId)
	if cached, found, err := cache.Get(key); err == nil && found {
		return cached, nil
	}

	quota, err := loadUserConcurrencyQuota(userId, common.GetTimestamp())
	if err != nil {
		return UserConcurrencyQuota{}, err
	}
	if setErr := cache.SetWithTTL(key, quota, concurrencyQuotaCacheTTL()); setErr != nil {
		common.SysError(common.LogText("concurrency quota cache set failed user=%d err=%v", userId, setErr))
	}
	return quota, nil
}

// loadUserConcurrencyQuota runs the aggregation behind GetUserConcurrencyQuota.
// expire_at is MIN(end_time): the moment the allowance next changes.
func loadUserConcurrencyQuota(userId int, now int64) (UserConcurrencyQuota, error) {
	var row struct {
		ConcurrencyLimit int64 `gorm:"column:concurrency_limit"`
		ExpireAt         int64 `gorm:"column:expire_at"`
	}
	err := DB.Table("user_subscriptions AS s").
		Select("COALESCE(SUM(p.max_concurrency), 0) AS concurrency_limit, COALESCE(MIN(s.end_time), 0) AS expire_at").
		Joins("JOIN subscription_plans AS p ON p.id = s.plan_id").
		Where("s.user_id = ? AND s.status = ? AND s.end_time > ? AND p.max_concurrency > 0", userId, "active", now).
		Scan(&row).Error
	if err != nil {
		return UserConcurrencyQuota{}, err
	}
	quota := UserConcurrencyQuota{ExpireAt: row.ExpireAt}
	if row.ConcurrencyLimit > 0 {
		quota.Limit = int(row.ConcurrencyLimit)
	}
	if quota.Limit <= 0 {
		// A user without concurrency plans has no allowance window either.
		quota.ExpireAt = 0
	}
	return quota, nil
}

// InvalidateUserConcurrencyQuota drops the cached allowance of one user. It is
// called from every write path that can change the value, so the change is
// visible cluster-wide immediately.
func InvalidateUserConcurrencyQuota(userId int) {
	if userId <= 0 {
		return
	}
	cache := getConcurrencyQuotaCache()
	if _, err := cache.DeleteMany([]string{concurrencyQuotaCacheKey(userId)}); err != nil {
		common.SysError(common.LogText("concurrency limit cache invalidate failed user=%d err=%v", userId, err))
	}
}

// PurgeUserConcurrencyQuotaCache drops every cached allowance. Plan CRUD uses
// it because a single plan edit can change the value of every buyer.
func PurgeUserConcurrencyQuotaCache() error {
	return getConcurrencyQuotaCache().Purge()
}

// CountActiveUserSubscriptionsByPlan counts the user's currently valid
// instances of one plan. Concurrency plans use it as their purchase limit so an
// add-on pack can be bought again once the previous one expired, while the
// limit still caps simultaneously held packs.
func CountActiveUserSubscriptionsByPlan(userId int, planId int, now int64) (int64, error) {
	if userId <= 0 || planId <= 0 {
		return 0, errors.New("invalid user id or plan id")
	}
	if now <= 0 {
		now = common.GetTimestamp()
	}
	var count int64
	err := DB.Model(&UserSubscription{}).
		Where("user_id = ? AND plan_id = ? AND status = ? AND end_time > ?", userId, planId, "active", now).
		Count(&count).Error
	if err != nil {
		return 0, err
	}
	return count, nil
}
