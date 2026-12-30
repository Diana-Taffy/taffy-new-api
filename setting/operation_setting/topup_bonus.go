package operation_setting

import (
	"encoding/json"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
)

const (
	TopUpBonusOptionKey = "payment_setting.topup_bonus"

	TopUpBonusThresholdGT  = "gt"  // 实付 > MinAmount 触发
	TopUpBonusThresholdGTE = "gte" // 实付 >= MinAmount 触发
)

var allowedTopUpBonusProviders = []string{
	"epay",
	"stripe",
	"waffo",
	"waffo_pancake",
}

type TopUpBonusTier struct {
	MinAmount float64 `json:"min_amount"`
	Rate      float64 `json:"rate"` // 小数比例，例如 0.05 表示 5%，0.08 表示 8%
}

type TopUpBonusPreset struct {
	Amount int    `json:"amount"`
	Label  string `json:"label,omitempty"`
}

type TopUpBonusConfig struct {
	Enabled             bool               `json:"enabled"`
	Title               string             `json:"title"`
	BadgeText           string             `json:"badge_text"`
	SubBadgeText        string             `json:"sub_badge_text"`
	Description         string             `json:"description"`
	FooterNote          string             `json:"footer_note"`
	StartTime           int64              `json:"start_time"`
	EndTime             int64              `json:"end_time"`
	ThresholdMode       string             `json:"threshold_mode"`
	MaxPayAmount        float64            `json:"max_pay_amount"`
	MaxBonusAmount      float64            `json:"max_bonus_amount"`
	ApplicableProviders []string           `json:"applicable_providers"`
	Tiers               []TopUpBonusTier   `json:"tiers"`
	Presets             []TopUpBonusPreset `json:"presets"`
	ShowRecentTicker    bool               `json:"show_recent_ticker"`
}

type TopUpBonusCalculation struct {
	Applied    bool
	Rate       float64
	TierMin    float64
	BonusQuota int
	TotalQuota int
}

func DefaultTopUpBonusConfig() TopUpBonusConfig {
	return TopUpBonusConfig{
		Enabled:             false,
		Title:               "限时充值返利：单笔实付大于 ¥100 最高立赠 +8% 额度！",
		BadgeText:           "限时充值返利",
		SubBadgeText:        "在线支付回调自动赠送到钱包",
		Description:         "单笔在线充值实付金额达标后，付款完成回调时系统自动额外加赠对应比例额度直接打入钱包余额，无需兑换码或人工申请。",
		FooterNote:          "",
		StartTime:           0,
		EndTime:             0,
		ThresholdMode:       TopUpBonusThresholdGT,
		MaxPayAmount:        0,
		MaxBonusAmount:      0,
		ApplicableProviders: []string{"epay"},
		Tiers: []TopUpBonusTier{
			{MinAmount: 100, Rate: 0.05},
			{MinAmount: 300, Rate: 0.06},
			{MinAmount: 500, Rate: 0.08},
		},
		Presets: []TopUpBonusPreset{
			{Amount: 108, Label: "开门红"},
			{Amount: 200, Label: "双喜临门"},
			{Amount: 500, Label: "五福临门"},
			{Amount: 666, Label: "六六大顺"},
			{Amount: 888, Label: "八方来财"},
			{Amount: 1000, Label: "满血鸿运"},
		},
		ShowRecentTicker: true,
	}
}

func cloneTopUpBonusConfig(cfg TopUpBonusConfig) TopUpBonusConfig {
	out := cfg
	if len(cfg.ApplicableProviders) > 0 {
		out.ApplicableProviders = append([]string(nil), cfg.ApplicableProviders...)
	} else {
		out.ApplicableProviders = []string{}
	}
	if len(cfg.Tiers) > 0 {
		out.Tiers = append([]TopUpBonusTier(nil), cfg.Tiers...)
	} else {
		out.Tiers = []TopUpBonusTier{}
	}
	if len(cfg.Presets) > 0 {
		out.Presets = append([]TopUpBonusPreset(nil), cfg.Presets...)
	} else {
		out.Presets = []TopUpBonusPreset{}
	}
	return out
}

func normalizeTopUpBonusConfig(cfg TopUpBonusConfig) TopUpBonusConfig {
	out := cloneTopUpBonusConfig(cfg)
	out.Title = strings.TrimSpace(out.Title)
	out.BadgeText = strings.TrimSpace(out.BadgeText)
	out.SubBadgeText = strings.TrimSpace(out.SubBadgeText)
	out.Description = strings.TrimSpace(out.Description)
	out.FooterNote = strings.TrimSpace(out.FooterNote)

	mode := strings.ToLower(strings.TrimSpace(out.ThresholdMode))
	if mode != TopUpBonusThresholdGTE {
		mode = TopUpBonusThresholdGT
	}
	out.ThresholdMode = mode

	if out.StartTime < 0 {
		out.StartTime = 0
	}
	if out.EndTime < 0 {
		out.EndTime = 0
	}
	if out.MaxPayAmount < 0 || math.IsNaN(out.MaxPayAmount) || math.IsInf(out.MaxPayAmount, 0) {
		out.MaxPayAmount = 0
	}
	if out.MaxBonusAmount < 0 || math.IsNaN(out.MaxBonusAmount) || math.IsInf(out.MaxBonusAmount, 0) {
		out.MaxBonusAmount = 0
	}

	seenProviders := make(map[string]struct{}, len(out.ApplicableProviders))
	cleanProviders := make([]string, 0, len(out.ApplicableProviders))
	for _, p := range out.ApplicableProviders {
		normalized := strings.ToLower(strings.TrimSpace(p))
		if !slices.Contains(allowedTopUpBonusProviders, normalized) {
			continue
		}
		if _, exists := seenProviders[normalized]; exists {
			continue
		}
		seenProviders[normalized] = struct{}{}
		cleanProviders = append(cleanProviders, normalized)
	}
	out.ApplicableProviders = cleanProviders

	sort.Slice(out.Tiers, func(i, j int) bool {
		if out.Tiers[i].MinAmount == out.Tiers[j].MinAmount {
			return out.Tiers[i].Rate < out.Tiers[j].Rate
		}
		return out.Tiers[i].MinAmount < out.Tiers[j].MinAmount
	})

	cleanPresets := make([]TopUpBonusPreset, 0, len(out.Presets))
	for _, preset := range out.Presets {
		if preset.Amount <= 0 {
			continue
		}
		cleanPresets = append(cleanPresets, TopUpBonusPreset{
			Amount: preset.Amount,
			Label:  strings.TrimSpace(preset.Label),
		})
	}
	out.Presets = cleanPresets

	return out
}

func GetTopUpBonusConfig() TopUpBonusConfig {
	common.OptionMapRWMutex.RLock()
	cfg := cloneTopUpBonusConfig(paymentSetting.TopUpBonus)
	common.OptionMapRWMutex.RUnlock()
	return normalizeTopUpBonusConfig(cfg)
}

func ValidateTopUpBonusOption(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return common.NewMessage("Top-up bonus configuration cannot be empty")
	}
	var cfg TopUpBonusConfig
	if err := json.Unmarshal([]byte(trimmed), &cfg); err != nil {
		return common.NewMessage("Invalid top-up bonus configuration JSON")
	}

	if len([]rune(strings.TrimSpace(cfg.Title))) > 120 {
		return common.NewMessage("Top-up bonus title cannot exceed 120 characters")
	}
	if len([]rune(strings.TrimSpace(cfg.BadgeText))) > 40 {
		return common.NewMessage("Top-up bonus badge cannot exceed 40 characters")
	}
	if len([]rune(strings.TrimSpace(cfg.SubBadgeText))) > 60 {
		return common.NewMessage("Top-up bonus sub-badge cannot exceed 60 characters")
	}
	if len([]rune(strings.TrimSpace(cfg.Description))) > 500 {
		return common.NewMessage("Top-up bonus description cannot exceed 500 characters")
	}
	if len([]rune(strings.TrimSpace(cfg.FooterNote))) > 300 {
		return common.NewMessage("Top-up bonus footer note cannot exceed 300 characters")
	}

	mode := strings.ToLower(strings.TrimSpace(cfg.ThresholdMode))
	if mode != "" && mode != TopUpBonusThresholdGT && mode != TopUpBonusThresholdGTE {
		return common.NewMessage("Invalid top-up bonus threshold mode")
	}
	if cfg.StartTime < 0 || cfg.EndTime < 0 {
		return common.NewMessage("Invalid top-up bonus schedule time")
	}
	if cfg.StartTime > 0 && cfg.EndTime > 0 && cfg.EndTime <= cfg.StartTime {
		return common.NewMessage("Top-up bonus end time must be later than start time")
	}
	if math.IsNaN(cfg.MaxPayAmount) || math.IsInf(cfg.MaxPayAmount, 0) || cfg.MaxPayAmount < 0 {
		return common.NewMessage("Top-up bonus max payment amount cannot be negative")
	}
	if math.IsNaN(cfg.MaxBonusAmount) || math.IsInf(cfg.MaxBonusAmount, 0) || cfg.MaxBonusAmount < 0 {
		return common.NewMessage("Top-up bonus max bonus amount cannot be negative")
	}

	for _, provider := range cfg.ApplicableProviders {
		normalized := strings.ToLower(strings.TrimSpace(provider))
		if !slices.Contains(allowedTopUpBonusProviders, normalized) {
			return common.NewMessage("Unsupported top-up bonus payment provider")
		}
	}

	if len(cfg.Tiers) > 20 {
		return common.NewMessage("Top-up bonus supports at most 20 tiers")
	}
	for _, tier := range cfg.Tiers {
		if math.IsNaN(tier.MinAmount) || math.IsInf(tier.MinAmount, 0) || tier.MinAmount < 0 {
			return common.NewMessage("Top-up bonus tier minimum amount cannot be negative")
		}
		if math.IsNaN(tier.Rate) || math.IsInf(tier.Rate, 0) || tier.Rate <= 0 || tier.Rate > 1 {
			return common.NewMessage("Top-up bonus tier rate must be between 0% and 100%")
		}
	}

	if len(cfg.Presets) > 12 {
		return common.NewMessage("Top-up bonus supports at most 12 preset cards")
	}
	for _, preset := range cfg.Presets {
		if preset.Amount <= 0 {
			return common.NewMessage("Top-up bonus preset amount must be greater than 0")
		}
		if len([]rune(strings.TrimSpace(preset.Label))) > 24 {
			return common.NewMessage("Top-up bonus preset label cannot exceed 24 characters")
		}
	}

	if cfg.Enabled {
		if len(cfg.Tiers) == 0 {
			return common.NewMessage("Add at least one rebate tier before enabling top-up bonus")
		}
		if len(cfg.ApplicableProviders) == 0 {
			return common.NewMessage("Select at least one payment gateway before enabling top-up bonus")
		}
	}

	return nil
}

func IsTopUpBonusActiveAt(cfg TopUpBonusConfig, nowUnix int64) bool {
	cfg = normalizeTopUpBonusConfig(cfg)
	if !cfg.Enabled || len(cfg.Tiers) == 0 || len(cfg.ApplicableProviders) == 0 {
		return false
	}
	if cfg.StartTime > 0 && nowUnix < cfg.StartTime {
		return false
	}
	if cfg.EndTime > 0 && nowUnix > cfg.EndTime {
		return false
	}
	return true
}

func MatchTopUpBonusTier(cfg TopUpBonusConfig, payMoney float64) (TopUpBonusTier, bool) {
	cfg = normalizeTopUpBonusConfig(cfg)
	if payMoney <= 0 || math.IsNaN(payMoney) || math.IsInf(payMoney, 0) {
		return TopUpBonusTier{}, false
	}
	dPay := decimal.NewFromFloat(payMoney)
	if cfg.MaxPayAmount > 0 && dPay.GreaterThan(decimal.NewFromFloat(cfg.MaxPayAmount)) {
		return TopUpBonusTier{}, false
	}

	var matched TopUpBonusTier
	found := false
	for _, tier := range cfg.Tiers {
		if tier.Rate <= 0 || tier.Rate > 1 || tier.MinAmount < 0 {
			continue
		}
		dMin := decimal.NewFromFloat(tier.MinAmount)
		eligible := false
		if cfg.ThresholdMode == TopUpBonusThresholdGTE {
			eligible = dPay.GreaterThanOrEqual(dMin)
		} else {
			eligible = dPay.GreaterThan(dMin)
		}
		if !eligible {
			continue
		}
		if !found || tier.MinAmount > matched.MinAmount || (tier.MinAmount == matched.MinAmount && tier.Rate > matched.Rate) {
			matched = tier
			found = true
		}
	}
	return matched, found
}

// CalculateTopUpBonus evaluates the active top-up bonus rules for a payment order.
// Threshold matching is based on the actual paid amount (payMoney), and bonus quota
// is calculated as baseQuota * matchedRate (optionally capped by MaxBonusAmount).
func CalculateTopUpBonus(cfg TopUpBonusConfig, provider string, payMoney float64, baseQuota int, nowUnix int64) TopUpBonusCalculation {
	result := TopUpBonusCalculation{
		TotalQuota: baseQuota,
	}
	if baseQuota <= 0 {
		return result
	}
	cfg = normalizeTopUpBonusConfig(cfg)
	if !IsTopUpBonusActiveAt(cfg, nowUnix) {
		return result
	}
	normalizedProvider := strings.ToLower(strings.TrimSpace(provider))
	if !slices.Contains(cfg.ApplicableProviders, normalizedProvider) {
		return result
	}

	tier, ok := MatchTopUpBonusTier(cfg, payMoney)
	if !ok {
		return result
	}

	dBonus := decimal.NewFromInt(int64(baseQuota)).
		Mul(decimal.NewFromFloat(tier.Rate)).
		Round(0)
	if cfg.MaxBonusAmount > 0 && common.QuotaPerUnit > 0 {
		dMaxBonus := decimal.NewFromFloat(cfg.MaxBonusAmount).
			Mul(decimal.NewFromFloat(common.QuotaPerUnit)).
			Round(0)
		if dBonus.GreaterThan(dMaxBonus) {
			dBonus = dMaxBonus
		}
	}
	bonusQuota, err := common.WalletQuotaFromDecimalStrict(dBonus)
	if err != nil || bonusQuota <= 0 {
		return result
	}

	totalQuota, err := common.WalletQuotaFromDecimalStrict(
		decimal.NewFromInt(int64(baseQuota)).Add(decimal.NewFromInt(int64(bonusQuota))),
	)
	if err != nil || totalQuota <= baseQuota {
		return result
	}

	return TopUpBonusCalculation{
		Applied:    true,
		Rate:       tier.Rate,
		TierMin:    tier.MinAmount,
		BonusQuota: bonusQuota,
		TotalQuota: totalQuota,
	}
}
