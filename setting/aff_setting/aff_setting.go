// Package aff_setting holds the administrator-configurable options of the
// invitation consumption rebate and withdrawal flow.
//
// The values live here instead of model/user.go so that every reader (the
// settlement task, the withdrawal controller and the console settings page)
// shares one clamped view of the stored option. Values loaded from the database
// are never trusted directly: the accessors below re-apply their bounds so a
// dirty hand-edited row cannot create an out-of-range rebate ratio or a negative
// withdrawal minimum.
package aff_setting

import (
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
)

// Option keys registered in common.OptionMap.
const (
	OptionKeyRebateEnabled       = "AffRebateEnabled"
	OptionKeyRebateRatio         = "AffRebateRatio"
	OptionKeyRebateFreezeDays    = "AffRebateFreezeDays"
	OptionKeyRequirePaidInvitee  = "AffRebateRequirePaidInvitee"
	OptionKeyRebateDailyCapQuota = "AffRebateDailyCapQuota"
	OptionKeyWithdrawMinQuota    = "AffWithdrawMinQuota"
	OptionKeyWithdrawMethods     = "AffWithdrawMethods"
	OptionKeyRebateEnabledAt     = "AffRebateEnabledAt"
	// OptionKeyPayoutCoolingHours is how long a freshly changed payout account
	// stays locked for withdrawals. 0 disables the cooling-down period.
	OptionKeyPayoutCoolingHours = "AffPayoutCoolingHours"
)

// RebateRatioScale is the denominator of the integer percentage ratio.
const RebateRatioScale = 100

// Bounds applied by the accessors. The administrator console configures a real
// rebate inside DefaultRebateRatio..MaxRecommendedRebateRatio; the hard bounds
// only reject values that would break the accounting.
const (
	DefaultRebateRatio      = 5
	MaxRebateRatio          = 30
	DefaultRebateFreezeDays = 7
	MaxRebateFreezeDays     = 90
	// DefaultPayoutCoolingHours keeps a changed payout account locked for a day.
	DefaultPayoutCoolingHours = 24
	// MaxPayoutCoolingHours is one week: anything longer is a misconfiguration.
	MaxPayoutCoolingHours       = 168
	MaxRecommendedRebateRatio   = 10
	secondsPerDay               = 86400
	defaultWithdrawMethodsValue = "balance,alipay,wechat"
)

// Withdrawal methods accepted by POST /api/user/aff/withdrawals.
const (
	WithdrawMethodBalance = "balance"
	WithdrawMethodAlipay  = "alipay"
	WithdrawMethodWechat  = "wechat"
)

// allWithdrawMethods is the supported method set in display order.
var allWithdrawMethods = []string{WithdrawMethodBalance, WithdrawMethodAlipay, WithdrawMethodWechat}

var (
	mu                 sync.RWMutex
	rebateEnabled      = false
	rebateRatio        = DefaultRebateRatio
	rebateFreezeDays   = DefaultRebateFreezeDays
	requirePaidInvitee = true
	rebateDailyCap     = 0
	withdrawMinQuota   = 0
	payoutCoolingHours = DefaultPayoutCoolingHours
	withdrawMethods    = slices.Clone(allWithdrawMethods)
	rebateEnabledAt    = int64(0)
)

// RebateEnabled reports whether the settlement task issues new rebates.
func RebateEnabled() bool {
	mu.RLock()
	defer mu.RUnlock()
	return rebateEnabled
}

// SetRebateEnabled stores the master switch.
func SetRebateEnabled(enabled bool) {
	mu.Lock()
	rebateEnabled = enabled
	mu.Unlock()
}

// RebateRatio returns the integer percentage applied to an invitee's
// consumption, clamped to 0..MaxRebateRatio.
func RebateRatio() int {
	mu.RLock()
	v := rebateRatio
	mu.RUnlock()
	return clampInt(v, 0, MaxRebateRatio)
}

// SetRebateRatio stores the ratio, clamped to 0..MaxRebateRatio.
func SetRebateRatio(ratio int) {
	mu.Lock()
	rebateRatio = clampInt(ratio, 0, MaxRebateRatio)
	mu.Unlock()
}

// RebateRatioValid reports whether a submitted ratio is acceptable.
func RebateRatioValid(ratio int) bool {
	return ratio >= 0 && ratio <= MaxRebateRatio
}

// RebateFreezeDays returns the freeze period in days, clamped to 0..MaxRebateFreezeDays.
func RebateFreezeDays() int {
	mu.RLock()
	v := rebateFreezeDays
	mu.RUnlock()
	return clampInt(v, 0, MaxRebateFreezeDays)
}

// SetRebateFreezeDays stores the freeze period, clamped to 0..MaxRebateFreezeDays.
func SetRebateFreezeDays(days int) {
	mu.Lock()
	rebateFreezeDays = clampInt(days, 0, MaxRebateFreezeDays)
	mu.Unlock()
}

// RebateFreezeDaysValid reports whether a submitted freeze period is acceptable.
func RebateFreezeDaysValid(days int) bool {
	return days >= 0 && days <= MaxRebateFreezeDays
}

// PayoutCoolingHours is the cooling-down period of a changed payout account, in hours.
// Zero means the period is disabled and a new account can be used immediately.
func PayoutCoolingHours() int {
	mu.RLock()
	v := payoutCoolingHours
	mu.RUnlock()
	return clampInt(v, 0, MaxPayoutCoolingHours)
}

// SetPayoutCoolingHours stores the cooling-down period, clamped to
// 0..MaxPayoutCoolingHours.
func SetPayoutCoolingHours(hours int) {
	mu.Lock()
	payoutCoolingHours = clampInt(hours, 0, MaxPayoutCoolingHours)
	mu.Unlock()
}

// PayoutCoolingSeconds is PayoutCoolingHours in seconds; 0 disables the check.
func PayoutCoolingSeconds() int64 {
	return int64(PayoutCoolingHours()) * 3600
}

// RequirePaidInvitee reports whether an invitee must have at least one
// successful top-up before their consumption earns a rebate.
func RequirePaidInvitee() bool {
	mu.RLock()
	defer mu.RUnlock()
	return requirePaidInvitee
}

// SetRequirePaidInvitee stores the paid-invitee switch.
func SetRequirePaidInvitee(require bool) {
	mu.Lock()
	requirePaidInvitee = require
	mu.Unlock()
}

// RebateDailyCapQuota returns the daily rebate cap per inviter in quota units.
// Zero means unlimited.
func RebateDailyCapQuota() int {
	mu.RLock()
	v := rebateDailyCap
	mu.RUnlock()
	if v < 0 {
		return 0
	}
	return v
}

// SetRebateDailyCapQuota stores the daily cap; negative values mean unlimited.
func SetRebateDailyCapQuota(quota int) {
	if quota < 0 {
		quota = 0
	}
	mu.Lock()
	rebateDailyCap = quota
	mu.Unlock()
}

// WithdrawMinQuota returns the minimum withdrawal amount in quota units. An
// unset or non-positive stored value falls back to one US dollar equivalent,
// because a zero minimum would let anyone withdraw dust and flood the manual
// review queue.
func WithdrawMinQuota() int {
	mu.RLock()
	v := withdrawMinQuota
	mu.RUnlock()
	if v <= 0 {
		return defaultWithdrawMinQuota()
	}
	return v
}

// SetWithdrawMinQuota stores the minimum withdrawal amount; negative values
// fall back to the default.
func SetWithdrawMinQuota(quota int) {
	if quota < 0 {
		quota = 0
	}
	mu.Lock()
	withdrawMinQuota = quota
	mu.Unlock()
}

// defaultWithdrawMinQuota is one dollar worth of quota under the current
// quota-per-unit setting.
func defaultWithdrawMinQuota() int {
	return common.QuotaFromFloat(common.QuotaPerUnit)
}

// WithdrawMethods returns the enabled withdrawal methods in display order.
func WithdrawMethods() []string {
	mu.RLock()
	defer mu.RUnlock()
	if len(withdrawMethods) == 0 {
		return []string{}
	}
	return slices.Clone(withdrawMethods)
}

// WithdrawMethodsValue renders the enabled methods as the stored CSV form.
func WithdrawMethodsValue() string {
	methods := WithdrawMethods()
	if len(methods) == 0 {
		return ""
	}
	return strings.Join(methods, ",")
}

// WithdrawMethodEnabled reports whether one method may be used for a withdrawal.
func WithdrawMethodEnabled(method string) bool {
	mu.RLock()
	defer mu.RUnlock()
	return slices.Contains(withdrawMethods, method)
}

// DefaultWithdrawMethodsValue is the initial value of the methods option.
func DefaultWithdrawMethodsValue() string {
	return defaultWithdrawMethodsValue
}

// SetWithdrawMethods parses a CSV list, keeps the known methods in canonical
// order and ignores unknown or duplicated entries.
func SetWithdrawMethods(raw string) {
	enabled := make([]string, 0, len(allWithdrawMethods))
	for _, method := range allWithdrawMethods {
		for candidate := range strings.SplitSeq(raw, ",") {
			if strings.TrimSpace(strings.ToLower(candidate)) == method {
				enabled = append(enabled, method)
				break
			}
		}
	}
	mu.Lock()
	withdrawMethods = enabled
	mu.Unlock()
}

// ParseWithdrawMethods normalizes an administrator-submitted method list so a
// caller can reject an invalid submission instead of silently storing nothing.
func ParseWithdrawMethods(raw string) ([]string, bool) {
	methods := make([]string, 0, len(allWithdrawMethods))
	for candidate := range strings.SplitSeq(raw, ",") {
		candidate = strings.ToLower(strings.TrimSpace(candidate))
		if candidate == "" {
			continue
		}
		if !slices.Contains(allWithdrawMethods, candidate) {
			return nil, false
		}
		if !slices.Contains(methods, candidate) {
			methods = append(methods, candidate)
		}
	}
	slices.SortFunc(methods, func(a string, b string) int {
		return indexOfMethod(a) - indexOfMethod(b)
	})
	return methods, true
}

// indexOfMethod returns the canonical position of a withdrawal method.
func indexOfMethod(method string) int {
	idx := slices.Index(allWithdrawMethods, method)
	if idx < 0 {
		return len(allWithdrawMethods)
	}
	return idx
}

// RebateEnabledAt returns the unix second at which the rebate switch was first
// turned on. Invitees registered before it keep their historical consumption
// unrewarded; invitees registered after it are rebated from their first request.
func RebateEnabledAt() int64 {
	mu.RLock()
	v := rebateEnabledAt
	mu.RUnlock()
	if v < 0 {
		return 0
	}
	return v
}

// SetRebateEnabledAt stores the enable timestamp. Negative values reset it to
// unset so a corrupt row cannot make every invitee look retroactively eligible.
func SetRebateEnabledAt(timestamp int64) {
	if timestamp < 0 {
		timestamp = 0
	}
	mu.Lock()
	rebateEnabledAt = timestamp
	mu.Unlock()
}

// FreezeSeconds converts the freeze period into seconds.
func FreezeSeconds() int64 {
	return int64(RebateFreezeDays()) * secondsPerDay
}

// ParseBoolOption reads the stored boolean form used by the option table.
func ParseBoolOption(value string) bool {
	return strings.TrimSpace(strings.ToLower(value)) == "true"
}

// FormatBoolOption renders a boolean for the option table.
func FormatBoolOption(value bool) string {
	return strconv.FormatBool(value)
}

// clampInt bounds value into [low, high].
func clampInt(value int, low int, high int) int {
	return min(max(value, low), high)
}
