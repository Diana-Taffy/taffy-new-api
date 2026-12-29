package model

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/aff_setting"
)

// AffiliateConfigOptionKey is the invitation option written by the upstream
// console: one JSON blob holding every affiliate switch. This deployment reads
// the flat AffRebate* keys instead, so an instance migrated from the upstream
// image silently runs with rebates disabled until the blob is copied across.
const AffiliateConfigOptionKey = "AffiliateConfig"

// affiliateConfigOption mirrors the JSON of AffiliateConfig. Every field is a
// pointer so "absent" stays distinguishable from "zero": a missing field must
// never be written as 0.
type affiliateConfigOption struct {
	Enabled           *bool    `json:"enabled"`
	RateBP            *int     `json:"rate_bp"`
	SettleDays        *int     `json:"settle_days"`
	MinWithdrawAmount *float64 `json:"min_withdraw_amount"`
}

// MigrateAffiliateConfig copies AffiliateConfig into the flat option keys the
// rebate code reads, filling only the keys the database does not have yet.
//
// It is idempotent and never overwrites a configured value: once the flat keys
// exist, a second run (or the periodic option sync) does nothing. A malformed
// blob is ignored instead of blocking startup.
func MigrateAffiliateConfig() {
	options, err := AllOption()
	if err != nil {
		common.SysError(common.LogText("failed to load options for affiliate migration: %s", err.Error()))
		return
	}
	persisted := make(map[string]string, len(options))
	for _, option := range options {
		persisted[option.Key] = option.Value
	}
	raw := strings.TrimSpace(persisted[AffiliateConfigOptionKey])
	if raw == "" {
		return
	}

	var config affiliateConfigOption
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		// The blob belongs to another build; nothing to copy.
		return
	}

	migrated := map[string]string{}
	// fill writes one legacy key when it is missing. resolve applies the setter
	// first, so the stored value is the clamped one that actually takes effect —
	// and it only runs when the key really is going to be written, so an
	// existing configuration is never touched.
	fill := func(key string, resolve func() string) {
		if _, exists := persisted[key]; exists {
			return
		}
		value := resolve()
		if err := UpdateOption(key, value); err != nil {
			common.SysError(common.LogText("failed to migrate %s from AffiliateConfig: %s", key, err.Error()))
			return
		}
		persisted[key] = value
		migrated[key] = value
	}

	if config.Enabled != nil {
		enabled := *config.Enabled
		fill(aff_setting.OptionKeyRebateEnabled, func() string {
			aff_setting.SetRebateEnabled(enabled)
			return aff_setting.FormatBoolOption(aff_setting.RebateEnabled())
		})
	}
	if config.RateBP != nil {
		// rate_bp counts hundredths of a percent (1000 -> 10%).
		ratio := int(math.Round(float64(*config.RateBP) / 100))
		fill(aff_setting.OptionKeyRebateRatio, func() string {
			aff_setting.SetRebateRatio(ratio)
			return strconv.Itoa(aff_setting.RebateRatio())
		})
	}
	if config.SettleDays != nil {
		days := *config.SettleDays
		fill(aff_setting.OptionKeyRebateFreezeDays, func() string {
			aff_setting.SetRebateFreezeDays(days)
			return strconv.Itoa(aff_setting.RebateFreezeDays())
		})
	}
	if config.MinWithdrawAmount != nil {
		quota := int(*config.MinWithdrawAmount * common.QuotaPerUnit)
		fill(aff_setting.OptionKeyWithdrawMinQuota, func() string {
			aff_setting.SetWithdrawMinQuota(quota)
			return strconv.Itoa(aff_setting.WithdrawMinQuota())
		})
	}

	if len(migrated) == 0 {
		return
	}
	common.SysLog(common.LogText("affiliate config migrated: ratio=%d freeze=%d min_withdraw=%d",
		aff_setting.RebateRatio(), aff_setting.RebateFreezeDays(), aff_setting.WithdrawMinQuota()))
}
