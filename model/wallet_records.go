package model

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

const (
	WalletRecordSourceAll        = "all"
	WalletRecordSourceOnline     = "online"
	WalletRecordSourceRedemption = "redemption"
	WalletRecordSourceAdmin      = "admin"

	maxWalletRecordsFetchLimit = 1000
)

// WalletRechargeRecord is the safe user-facing DTO returned by
// GET /api/user/wallet/records. It never exposes admin operator identity or IP.
type WalletRechargeRecord struct {
	ID            string  `json:"id"`
	Source        string  `json:"source"`
	Action        string  `json:"action"`
	QuotaDelta    int64   `json:"quota_delta"`
	BonusQuota    int64   `json:"bonus_quota,omitempty"`
	BonusRate     float64 `json:"bonus_rate,omitempty"`
	Money         float64 `json:"money,omitempty"`
	PaymentMethod string  `json:"payment_method,omitempty"`
	TradeNo       string  `json:"trade_no,omitempty"`
	Remark        string  `json:"remark,omitempty"`
	CreatedAt     int64   `json:"created_at"`
}

type walletAuditOp struct {
	Action string         `json:"action"`
	Params map[string]any `json:"params,omitempty"`
}

type walletLogOther struct {
	Op           *walletAuditOp         `json:"op,omitempty"`
	ContentI18n  []walletI18nLogSegment `json:"content_i18n,omitempty"`
	ContentParts []walletI18nLogSegment `json:"content_parts,omitempty"`
}

func walletLogRecordID(entry Log) string {
	if entry.Id > 0 {
		return fmt.Sprintf("log-%d", entry.Id)
	}
	if entry.RequestId != "" {
		return "log-" + entry.RequestId
	}
	return fmt.Sprintf("log-%d-%d", entry.CreatedAt, entry.Quota)
}

type walletI18nLogSegment struct {
	Key    string         `json:"key,omitempty"`
	Params map[string]any `json:"params,omitempty"`
}

var (
	reCurrencyQuota = regexp.MustCompile(`[\$¥￥]\s*([0-9]+(?:\.[0-9]+)?)`)
	reRedeemCodeID  = regexp.MustCompile(`(?:code ID|兑换码\s*#?)\s*#?(\d+)`)
)

func NormalizeWalletRecordSource(source string) string {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case WalletRecordSourceOnline:
		return WalletRecordSourceOnline
	case WalletRecordSourceRedemption:
		return WalletRecordSourceRedemption
	case WalletRecordSourceAdmin:
		return WalletRecordSourceAdmin
	default:
		return WalletRecordSourceAll
	}
}

func anyToInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int64:
		return n, true
	case float64:
		return int64(math.Round(n)), true
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return i, true
		}
		if f, err := n.Float64(); err == nil {
			return int64(math.Round(f)), true
		}
	case string:
		if i, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64); err == nil {
			return i, true
		}
	}
	return 0, false
}

func anyToString(v any) string {
	switch s := v.(type) {
	case string:
		return s
	case fmt.Stringer:
		return s.String()
	case int:
		return strconv.Itoa(s)
	case int64:
		return strconv.FormatInt(s, 10)
	case float64:
		if s == math.Trunc(s) {
			return strconv.FormatInt(int64(s), 10)
		}
		return strconv.FormatFloat(s, 'f', -1, 64)
	}
	return ""
}

func parseFormattedQuotaToRaw(text string) int64 {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0
	}
	qpu := common.QuotaPerUnit
	if qpu <= 0 {
		qpu = 500000
	}
	if m := reCurrencyQuota.FindStringSubmatch(trimmed); len(m) == 2 {
		if amount, err := strconv.ParseFloat(m[1], 64); err == nil && amount > 0 {
			return int64(math.Round(amount * qpu))
		}
	}
	// Fallback: plain integer quota string
	cleaned := strings.ReplaceAll(trimmed, ",", "")
	cleaned = strings.TrimSuffix(strings.TrimSpace(cleaned), " tokens")
	if raw, err := strconv.ParseInt(strings.TrimSpace(cleaned), 10, 64); err == nil && raw > 0 {
		return raw
	}
	return 0
}

func parseTopupLogToWalletRecord(entry Log) (WalletRechargeRecord, bool) {
	var parsed walletLogOther
	if strings.TrimSpace(entry.Other) != "" {
		_ = json.Unmarshal([]byte(entry.Other), &parsed)
	}

	// 1. Admin quota adjustments (add / subtract / override)
	if parsed.Op != nil {
		switch parsed.Op.Action {
		case "user.quota_add", "user.quota_subtract", "user.quota_override":
			params := parsed.Op.Params
			var delta int64
			fromVal, hasFrom := anyToInt64(params["from"])
			toVal, hasTo := anyToInt64(params["to"])
			if hasFrom && hasTo {
				delta = toVal - fromVal
			} else if q, ok := anyToInt64(params["quota"]); ok {
				if parsed.Op.Action == "user.quota_subtract" {
					delta = -q
				} else {
					delta = q
				}
			}
			action := strings.TrimPrefix(parsed.Op.Action, "user.quota_")
			remark := strings.TrimSpace(anyToString(params["remark"]))
			return WalletRechargeRecord{
				ID:         walletLogRecordID(entry),
				Source:     WalletRecordSourceAdmin,
				Action:     action,
				QuotaDelta: delta,
				Remark:     remark,
				CreatedAt:  entry.CreatedAt,
			}, true
		}
	}

	// 2. Redemption code top-ups
	isRedemption := false
	var redeemQuotaStr string
	var redeemID string
	segments := parsed.ContentParts
	if len(segments) == 0 {
		segments = parsed.ContentI18n
	}
	for _, seg := range segments {
		if strings.Contains(strings.ToLower(seg.Key), "redemption code") {
			isRedemption = true
			if seg.Params != nil {
				redeemQuotaStr = anyToString(seg.Params["quota"])
				redeemID = anyToString(seg.Params["id"])
			}
			break
		}
	}
	if !isRedemption {
		lower := strings.ToLower(entry.Content)
		if strings.Contains(lower, "redemption code") || strings.Contains(entry.Content, "兑换码") {
			isRedemption = true
		}
	}
	if isRedemption {
		quotaDelta := int64(entry.Quota)
		if quotaDelta <= 0 {
			quotaDelta = parseFormattedQuotaToRaw(redeemQuotaStr)
		}
		if quotaDelta <= 0 {
			quotaDelta = parseFormattedQuotaToRaw(entry.Content)
		}
		if redeemID == "" {
			if m := reRedeemCodeID.FindStringSubmatch(entry.Content); len(m) == 2 {
				redeemID = m[1]
			}
		}
		tradeNo := ""
		if redeemID != "" {
			tradeNo = "#" + redeemID
		}
		return WalletRechargeRecord{
			ID:         walletLogRecordID(entry),
			Source:     WalletRecordSourceRedemption,
			Action:     "topup",
			QuotaDelta: quotaDelta,
			TradeNo:    tradeNo,
			CreatedAt:  entry.CreatedAt,
		}, true
	}

	return WalletRechargeRecord{}, false
}

// GetUserWalletRechargeRecords returns a unified, paginated list of completed
// balance recharge records for a single user across online payments, redemption
// codes, and administrator quota adjustments (including admin remarks).
func GetUserWalletRechargeRecords(userId int, source string, page int, pageSize int) ([]WalletRechargeRecord, int64, error) {
	if userId <= 0 {
		return []WalletRechargeRecord{}, 0, nil
	}
	source = NormalizeWalletRecordSource(source)
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 10
	}
	if pageSize > 100 {
		pageSize = 100
	}

	records := make([]WalletRechargeRecord, 0, 32)
	qpu := common.QuotaPerUnit
	if qpu <= 0 {
		qpu = 500000
	}

	if source == WalletRecordSourceAll || source == WalletRecordSourceOnline {
		var topups []TopUp
		if err := DB.Where("user_id = ? AND status = ?", userId, common.TopUpStatusSuccess).
			Order("id DESC").
			Limit(maxWalletRecordsFetchLimit).
			Find(&topups).Error; err != nil {
			return nil, 0, err
		}
		for _, t := range topups {
			ts := t.CompleteTime
			if ts <= 0 {
				ts = t.CreateTime
			}
			quotaDelta := int64(math.Round(float64(t.Amount) * qpu))
			if t.PaymentProvider == PaymentProviderStripe && t.Money > 0 {
				quotaDelta = int64(math.Round(t.Money * qpu))
			} else if quotaDelta <= 0 && t.Money > 0 {
				quotaDelta = int64(math.Round(t.Money * qpu))
			}
			if t.BonusQuota > 0 {
				quotaDelta += t.BonusQuota
			}
			method := strings.TrimSpace(t.PaymentMethod)
			if method == "" {
				method = strings.TrimSpace(t.PaymentProvider)
			}
			records = append(records, WalletRechargeRecord{
				ID:            fmt.Sprintf("topup-%d", t.Id),
				Source:        WalletRecordSourceOnline,
				Action:        "topup",
				QuotaDelta:    quotaDelta,
				BonusQuota:    t.BonusQuota,
				BonusRate:     t.BonusRate,
				Money:         t.Money,
				PaymentMethod: method,
				TradeNo:       t.TradeNo,
				CreatedAt:     ts,
			})
		}
	}

	if source == WalletRecordSourceAll || source == WalletRecordSourceRedemption || source == WalletRecordSourceAdmin {
		logDB := LOG_DB
		if logDB == nil {
			logDB = DB
		}
		var topupLogs []Log
		if err := logDB.
			Select("id, user_id, created_at, type, content, quota, other").
			Where("user_id = ? AND type = ?", userId, LogTypeTopup).
			Order("created_at DESC, id DESC").
			Limit(maxWalletRecordsFetchLimit).
			Find(&topupLogs).Error; err != nil {
			return nil, 0, err
		}
		for _, entry := range topupLogs {
			rec, ok := parseTopupLogToWalletRecord(entry)
			if !ok {
				continue
			}
			if source != WalletRecordSourceAll && rec.Source != source {
				continue
			}
			records = append(records, rec)
		}
	}

	sort.SliceStable(records, func(i, j int) bool {
		if records[i].CreatedAt != records[j].CreatedAt {
			return records[i].CreatedAt > records[j].CreatedAt
		}
		return records[i].ID > records[j].ID
	})

	total := int64(len(records))
	start := (page - 1) * pageSize
	if start >= len(records) {
		return []WalletRechargeRecord{}, total, nil
	}
	end := min(start+pageSize, len(records))
	return records[start:end], total, nil
}
