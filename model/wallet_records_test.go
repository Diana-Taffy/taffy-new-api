package model

import (
	"encoding/json"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestParseTopupLogToWalletRecord_AdminWithRemark(t *testing.T) {
	otherBytes, err := json.Marshal(AuditOther{
		AdminInfo: &AuditAdminInfo{
			AdminID:       1,
			AdminUsername: "secret_root_admin",
			AdminRole:     common.RoleRootUser,
		},
		Op: &AuditOperation{
			Action: "user.quota_add",
			Params: AuditFields{
				"from":   1000000,
				"to":     20175000,
				"quota":  19175000,
				"remark": "GPT-福利全模型不降智(高缓)降智补偿",
			},
		},
	})
	require.NoError(t, err)

	rec, ok := parseTopupLogToWalletRecord(Log{
		Id:        42,
		UserId:    7,
		CreatedAt: 1766028283,
		Type:      LogTypeTopup,
		Content:   "Adjusted user quota",
		Other:     string(otherBytes),
	})
	require.True(t, ok)
	require.Equal(t, WalletRecordSourceAdmin, rec.Source)
	require.Equal(t, "add", rec.Action)
	require.EqualValues(t, 19175000, rec.QuotaDelta)
	require.Equal(t, "GPT-福利全模型不降智(高缓)降智补偿", rec.Remark)

	// Confirm serialized DTO never leaks admin identity.
	rawDTO, err := json.Marshal(rec)
	require.NoError(t, err)
	require.NotContains(t, string(rawDTO), "secret_root_admin")
	require.NotContains(t, string(rawDTO), "admin_info")
}

func TestParseTopupLogToWalletRecord_AdminSubtractAndOverride(t *testing.T) {
	otherSub, _ := json.Marshal(AuditOther{
		Op: &AuditOperation{
			Action: "user.quota_subtract",
			Params: AuditFields{
				"from":   5000000,
				"to":     3000000,
				"quota":  2000000,
				"remark": "重复充值冲正",
			},
		},
	})
	recSub, ok := parseTopupLogToWalletRecord(Log{Id: 43, CreatedAt: 100, Type: LogTypeTopup, Other: string(otherSub)})
	require.True(t, ok)
	require.Equal(t, "subtract", recSub.Action)
	require.EqualValues(t, -2000000, recSub.QuotaDelta)
	require.Equal(t, "重复充值冲正", recSub.Remark)

	otherOver, _ := json.Marshal(AuditOther{
		Op: &AuditOperation{
			Action: "user.quota_override",
			Params: AuditFields{
				"from": 1000000,
				"to":   6000000,
			},
		},
	})
	recOver, ok := parseTopupLogToWalletRecord(Log{Id: 44, CreatedAt: 101, Type: LogTypeTopup, Other: string(otherOver)})
	require.True(t, ok)
	require.Equal(t, "override", recOver.Action)
	require.EqualValues(t, 5000000, recOver.QuotaDelta)
	require.Empty(t, recOver.Remark)
}

func TestParseTopupLogToWalletRecord_RedemptionAndSkipNonRecharge(t *testing.T) {
	prevQPU := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	defer func() { common.QuotaPerUnit = prevQPU }()

	// Historical redemption log (Quota=0, formatted amount inside content_i18n)
	otherHist, _ := json.Marshal(map[string]any{
		"content_i18n": []map[string]any{
			{
				"key": "Topped up {{quota}} with a redemption code, code ID {{id}}",
				"params": map[string]any{
					"quota": "$200.00",
					"id":    5759,
				},
			},
		},
	})
	recHist, ok := parseTopupLogToWalletRecord(Log{
		Id:        50,
		CreatedAt: 200,
		Type:      LogTypeTopup,
		Quota:     0,
		Content:   "Topped up $200.00 with a redemption code, code ID 5759",
		Other:     string(otherHist),
	})
	require.True(t, ok)
	require.Equal(t, WalletRecordSourceRedemption, recHist.Source)
	require.EqualValues(t, 100000000, recHist.QuotaDelta)
	require.Equal(t, "#5759", recHist.TradeNo)

	// New redemption log with exact Quota column populated
	recNew, ok := parseTopupLogToWalletRecord(Log{
		Id:        51,
		CreatedAt: 201,
		Type:      LogTypeTopup,
		Quota:     50000000,
		Content:   "Topped up $100.00 with a redemption code, code ID 5800",
	})
	require.True(t, ok)
	require.Equal(t, WalletRecordSourceRedemption, recNew.Source)
	require.EqualValues(t, 50000000, recNew.QuotaDelta)
	require.Equal(t, "#5800", recNew.TradeNo)

	// Online topup log & subscription purchase log should be skipped (online comes from topups table)
	_, okOnline := parseTopupLogToWalletRecord(Log{
		Id:      52,
		Type:    LogTypeTopup,
		Content: "Online top-up succeeded, amount added: $50.00, payment amount: 50.00",
	})
	require.False(t, okOnline)

	_, okSub := parseTopupLogToWalletRecord(Log{
		Id:      53,
		Type:    LogTypeTopup,
		Content: "Subscription purchased, plan: deepseek破甲天卡, payment amount: 15.00, payment method: balance",
	})
	require.False(t, okSub)
}
