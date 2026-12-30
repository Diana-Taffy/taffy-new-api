package operation_setting

import (
	"encoding/json"
	"testing"

	"github.com/QuantumNous/new-api/common"
)

func TestValidateTopUpBonusOption(t *testing.T) {
	validCfg := DefaultTopUpBonusConfig()
	validCfg.Enabled = true
	rawValid, err := json.Marshal(validCfg)
	if err != nil {
		t.Fatalf("marshal valid config: %v", err)
	}
	if err := ValidateTopUpBonusOption(string(rawValid)); err != nil {
		t.Fatalf("expected valid config to pass, got: %v", err)
	}

	// Reject rate > 1 (e.g. mistakenly entering 8 instead of 0.08)
	badRate := validCfg
	badRate.Tiers = []TopUpBonusTier{{MinAmount: 100, Rate: 8}}
	rawBadRate, _ := json.Marshal(badRate)
	if err := ValidateTopUpBonusOption(string(rawBadRate)); err == nil {
		t.Fatalf("expected rate > 1 to fail validation")
	}

	// Reject unknown provider
	badProvider := validCfg
	badProvider.ApplicableProviders = []string{"admin"}
	rawBadProvider, _ := json.Marshal(badProvider)
	if err := ValidateTopUpBonusOption(string(rawBadProvider)); err == nil {
		t.Fatalf("expected unsupported provider to fail validation")
	}

	// Reject end_time <= start_time
	badWindow := validCfg
	badWindow.StartTime = 2000
	badWindow.EndTime = 1000
	rawBadWindow, _ := json.Marshal(badWindow)
	if err := ValidateTopUpBonusOption(string(rawBadWindow)); err == nil {
		t.Fatalf("expected end_time <= start_time to fail validation")
	}

	// Reject enabled without tiers
	noTiers := validCfg
	noTiers.Tiers = nil
	rawNoTiers, _ := json.Marshal(noTiers)
	if err := ValidateTopUpBonusOption(string(rawNoTiers)); err == nil {
		t.Fatalf("expected enabled config without tiers to fail validation")
	}
}

func TestCalculateTopUpBonusTiersAndBounds(t *testing.T) {
	origQPU := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	defer func() { common.QuotaPerUnit = origQPU }()

	cfg := DefaultTopUpBonusConfig()
	cfg.Enabled = true
	cfg.ThresholdMode = TopUpBonusThresholdGT
	cfg.ApplicableProviders = []string{"epay"}
	cfg.Tiers = []TopUpBonusTier{
		{MinAmount: 100, Rate: 0.05},
		{MinAmount: 300, Rate: 0.06},
		{MinAmount: 500, Rate: 0.08},
	}

	now := int64(1700000000)

	// Strictly > 100: 100 does NOT trigger
	res := CalculateTopUpBonus(cfg, "epay", 100, 100*500000, now)
	if res.Applied || res.BonusQuota != 0 {
		t.Fatalf("expected payMoney=100 under gt mode not to trigger, got %+v", res)
	}

	// 108 -> triggers 5% tier: 108 * 500000 * 0.05 = 2,700,000
	res = CalculateTopUpBonus(cfg, "epay", 108, 108*500000, now)
	if !res.Applied || res.Rate != 0.05 || res.BonusQuota != 2700000 {
		t.Fatalf("expected 5%% bonus (2700000) for 108, got %+v", res)
	}

	// 350 -> triggers 6% tier
	res = CalculateTopUpBonus(cfg, "epay", 350, 350*500000, now)
	if !res.Applied || res.Rate != 0.06 || res.BonusQuota != 10500000 {
		t.Fatalf("expected 6%% bonus (10500000) for 350, got %+v", res)
	}

	// 666 -> triggers 8% tier: 666 * 500000 * 0.08 = 26,640,000 (¥53.28)
	res = CalculateTopUpBonus(cfg, "epay", 666, 666*500000, now)
	if !res.Applied || res.Rate != 0.08 || res.BonusQuota != 26640000 {
		t.Fatalf("expected 8%% bonus (26640000) for 666, got %+v", res)
	}

	// Non-enabled provider does not trigger
	res = CalculateTopUpBonus(cfg, "stripe", 666, 666*500000, now)
	if res.Applied {
		t.Fatalf("expected stripe not to trigger when only epay is enabled")
	}

	// Adding stripe enables it
	cfg.ApplicableProviders = []string{"epay", "stripe"}
	res = CalculateTopUpBonus(cfg, "stripe", 666, 666*500000, now)
	if !res.Applied || res.Rate != 0.08 {
		t.Fatalf("expected stripe to trigger once enabled, got %+v", res)
	}

	// ThresholdMode GTE triggers at exact boundary
	cfg.ThresholdMode = TopUpBonusThresholdGTE
	res = CalculateTopUpBonus(cfg, "epay", 100, 100*500000, now)
	if !res.Applied || res.Rate != 0.05 || res.BonusQuota != 2500000 {
		t.Fatalf("expected gte mode to trigger at 100, got %+v", res)
	}

	// MaxPayAmount rejects orders over upper bound
	cfg.MaxPayAmount = 1000
	res = CalculateTopUpBonus(cfg, "epay", 1001, 1001*500000, now)
	if res.Applied {
		t.Fatalf("expected payMoney > MaxPayAmount not to trigger, got %+v", res)
	}

	// MaxBonusAmount caps bonus quota
	cfg.MaxPayAmount = 0
	cfg.MaxBonusAmount = 50
	res = CalculateTopUpBonus(cfg, "epay", 1000, 1000*500000, now)
	if !res.Applied || res.BonusQuota != 50*500000 {
		t.Fatalf("expected bonus capped at 50*500000, got %+v", res)
	}

	// Time window checks
	cfg.StartTime = now + 60
	cfg.EndTime = now + 3600
	if CalculateTopUpBonus(cfg, "epay", 200, 200*500000, now).Applied {
		t.Fatalf("expected bonus inactive before StartTime")
	}
	if !CalculateTopUpBonus(cfg, "epay", 200, 200*500000, now+120).Applied {
		t.Fatalf("expected bonus active inside time window")
	}
	if CalculateTopUpBonus(cfg, "epay", 200, 200*500000, now+3601).Applied {
		t.Fatalf("expected bonus inactive after EndTime")
	}
}
