package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/aff_setting"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// affiliateMigrationReset clears the invitation options and restores the defaults.
func affiliateMigrationReset(t *testing.T) {
	t.Helper()
	require.NoError(t, DB.AutoMigrate(&Option{}))
	DB.Exec("DELETE FROM options WHERE key IN ?", []string{
		AffiliateConfigOptionKey,
		aff_setting.OptionKeyRebateEnabled,
		aff_setting.OptionKeyRebateRatio,
		aff_setting.OptionKeyRebateFreezeDays,
		aff_setting.OptionKeyWithdrawMinQuota,
	})
	affTestOptions()
	// The package tests do not run the full option bootstrap, so the map the
	// option writers touch has to exist.
	common.OptionMapRWMutex.Lock()
	if common.OptionMap == nil {
		common.OptionMap = map[string]string{}
	}
	for _, key := range []string{
		AffiliateConfigOptionKey,
		aff_setting.OptionKeyRebateEnabled,
		aff_setting.OptionKeyRebateRatio,
		aff_setting.OptionKeyRebateFreezeDays,
		aff_setting.OptionKeyWithdrawMinQuota,
	} {
		delete(common.OptionMap, key)
	}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		DB.Exec("DELETE FROM options WHERE key IN ?", []string{
			AffiliateConfigOptionKey,
			aff_setting.OptionKeyRebateEnabled,
			aff_setting.OptionKeyRebateRatio,
			aff_setting.OptionKeyRebateFreezeDays,
			aff_setting.OptionKeyWithdrawMinQuota,
		})
		affTestOptions()
	})
}

// storeAffiliateConfig writes the upstream JSON blob the migration reads.
func storeAffiliateConfig(t *testing.T, value string) {
	t.Helper()
	require.NoError(t, DB.Save(&Option{Key: AffiliateConfigOptionKey, Value: value}).Error)
}

// storedOption reads one option straight from the database.
func storedOption(t *testing.T, key string) (string, bool) {
	t.Helper()
	var option Option
	err := DB.Where("key = ?", key).First(&option).Error
	if err != nil {
		return "", false
	}
	return option.Value, true
}

func TestMigrateAffiliateConfigFillsMissingKeys(t *testing.T) {
	affiliateMigrationReset(t)
	storeAffiliateConfig(t, `{"enabled":true,"rate_bp":1000,"settle_days":3,"min_withdraw_amount":10}`)

	MigrateAffiliateConfig()

	cases := map[string]string{
		aff_setting.OptionKeyRebateEnabled:    "true",
		aff_setting.OptionKeyRebateRatio:      "10",
		aff_setting.OptionKeyRebateFreezeDays: "3",
		// 10 dollars at the current quota-per-unit.
		aff_setting.OptionKeyWithdrawMinQuota: "5000000",
	}
	for key, want := range cases {
		got, ok := storedOption(t, key)
		require.True(t, ok, key+" must be written to the options table")
		assert.Equal(t, want, got, key)
	}
	assert.Equal(t, 10, aff_setting.RebateRatio())
	assert.Equal(t, 3, aff_setting.RebateFreezeDays())
	assert.Equal(t, 5000000, aff_setting.WithdrawMinQuota())
	assert.True(t, aff_setting.RebateEnabled())
}

func TestMigrateAffiliateConfigNeverOverwritesExistingValues(t *testing.T) {
	affiliateMigrationReset(t)
	require.NoError(t, UpdateOption(aff_setting.OptionKeyRebateRatio, "20"))
	storeAffiliateConfig(t, `{"enabled":false,"rate_bp":1000,"settle_days":3,"min_withdraw_amount":10}`)

	MigrateAffiliateConfig()

	ratio, ok := storedOption(t, aff_setting.OptionKeyRebateRatio)
	require.True(t, ok)
	assert.Equal(t, "20", ratio, "an existing ratio must survive the migration")
	assert.Equal(t, 20, aff_setting.RebateRatio())

	// The keys that were missing are still filled in.
	freeze, ok := storedOption(t, aff_setting.OptionKeyRebateFreezeDays)
	require.True(t, ok)
	assert.Equal(t, "3", freeze)
	enabled, ok := storedOption(t, aff_setting.OptionKeyRebateEnabled)
	require.True(t, ok)
	assert.Equal(t, "false", enabled)
}

func TestMigrateAffiliateConfigIgnoresBadInput(t *testing.T) {
	affiliateMigrationReset(t)

	// Malformed JSON: nothing is written and nothing panics.
	storeAffiliateConfig(t, `{"enabled":`)
	MigrateAffiliateConfig()
	for _, key := range []string{
		aff_setting.OptionKeyRebateEnabled,
		aff_setting.OptionKeyRebateRatio,
		aff_setting.OptionKeyRebateFreezeDays,
		aff_setting.OptionKeyWithdrawMinQuota,
	} {
		_, ok := storedOption(t, key)
		assert.False(t, ok, key+" must stay absent for a malformed blob")
	}

	// Only one field present: only that key is written.
	DB.Exec("DELETE FROM options WHERE key = ?", AffiliateConfigOptionKey)
	storeAffiliateConfig(t, `{"settle_days":5}`)
	MigrateAffiliateConfig()
	freeze, ok := storedOption(t, aff_setting.OptionKeyRebateFreezeDays)
	require.True(t, ok)
	assert.Equal(t, "5", freeze)
	_, ok = storedOption(t, aff_setting.OptionKeyRebateRatio)
	assert.False(t, ok, "an absent field must not be written as 0")
}

func TestMigrateAffiliateConfigClampsOutOfRangeValues(t *testing.T) {
	affiliateMigrationReset(t)
	storeAffiliateConfig(t, `{"enabled":true,"rate_bp":-1,"settle_days":999,"min_withdraw_amount":-5}`)

	MigrateAffiliateConfig()

	ratio, ok := storedOption(t, aff_setting.OptionKeyRebateRatio)
	require.True(t, ok)
	assert.Equal(t, "0", ratio, "a negative rate collapses to zero")

	freeze, ok := storedOption(t, aff_setting.OptionKeyRebateFreezeDays)
	require.True(t, ok)
	assert.Equal(t, "90", freeze, "the freeze period is capped at the setting maximum")

	// WithdrawMinQuota maps zero or below to the one-dollar default, so a
	// negative amount cannot produce a free-for-all minimum.
	minWithdraw, ok := storedOption(t, aff_setting.OptionKeyWithdrawMinQuota)
	require.True(t, ok)
	assert.Equal(t, "500000", minWithdraw)
}

func TestMigrateAffiliateConfigIsIdempotent(t *testing.T) {
	affiliateMigrationReset(t)
	storeAffiliateConfig(t, `{"enabled":true,"rate_bp":1000,"settle_days":3,"min_withdraw_amount":10}`)

	MigrateAffiliateConfig()
	first := map[string]string{}
	for _, key := range []string{
		aff_setting.OptionKeyRebateEnabled,
		aff_setting.OptionKeyRebateRatio,
		aff_setting.OptionKeyRebateFreezeDays,
		aff_setting.OptionKeyWithdrawMinQuota,
	} {
		value, ok := storedOption(t, key)
		require.True(t, ok)
		first[key] = value
	}

	// A changed blob must not leak into the already migrated keys.
	DB.Exec("DELETE FROM options WHERE key = ?", AffiliateConfigOptionKey)
	storeAffiliateConfig(t, `{"enabled":false,"rate_bp":2000,"settle_days":9,"min_withdraw_amount":20}`)
	MigrateAffiliateConfig()

	for key, want := range first {
		got, ok := storedOption(t, key)
		require.True(t, ok)
		assert.Equal(t, want, got, key+" must not change on a second run")
	}

	var count int64
	require.NoError(t, DB.Model(&Option{}).Where("key = ?", aff_setting.OptionKeyRebateRatio).Count(&count).Error)
	assert.EqualValues(t, 1, count)
}
