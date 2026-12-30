package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestMaskBonusUsername(t *testing.T) {
	cases := map[string]string{
		"":      "u***",
		"a":     "a***",
		"ab":    "a***",
		"yuan":  "y***n",
		"alice": "a***e",
		"张三丰":   "张***丰",
	}
	for input, want := range cases {
		if got := MaskBonusUsername(input); got != want {
			t.Errorf("MaskBonusUsername(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestRechargeEpayWithBonusAtomicAndIdempotent(t *testing.T) {
	origDB := DB
	origLogDB := LOG_DB
	origQPU := common.QuotaPerUnit
	defer func() {
		DB = origDB
		LOG_DB = origLogDB
		common.QuotaPerUnit = origQPU
	}()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&User{}, &TopUp{}, &Log{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	DB = db
	LOG_DB = db
	common.QuotaPerUnit = 500000

	user := &User{
		Username: "yuanwen",
		Quota:    1000,
	}
	if err := db.Create(user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}

	bonusQuota := int64(16 * 500000) // +8% on 200
	order := &TopUp{
		UserId:          user.Id,
		Amount:          200,
		Money:           200,
		BonusRate:       0.08,
		BonusQuota:      bonusQuota,
		TradeNo:         "USR1NO_BONUS_TEST",
		PaymentMethod:   "alipay",
		PaymentProvider: PaymentProviderEpay,
		CreateTime:      1700000000,
		Status:          common.TopUpStatusPending,
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create topup: %v", err)
	}

	// First callback credits base (200 * 500000) + bonus (16 * 500000)
	alreadyDone, err := RechargeEpay(order.TradeNo, "alipay", "127.0.0.1")
	if err != nil {
		t.Fatalf("first RechargeEpay failed: %v", err)
	}
	if alreadyDone {
		t.Fatalf("expected alreadyDone=false on first callback")
	}

	var refreshed User
	if err := db.First(&refreshed, user.Id).Error; err != nil {
		t.Fatalf("load user: %v", err)
	}
	wantQuota := 1000 + 200*500000 + int(bonusQuota)
	if refreshed.Quota != wantQuota {
		t.Fatalf("user quota = %d, want %d", refreshed.Quota, wantQuota)
	}

	// Duplicate callback must be idempotent and NOT re-credit bonus
	alreadyDone, err = RechargeEpay(order.TradeNo, "alipay", "127.0.0.1")
	if err != nil {
		t.Fatalf("duplicate RechargeEpay failed: %v", err)
	}
	if !alreadyDone {
		t.Fatalf("expected alreadyDone=true on duplicate callback")
	}
	if err := db.First(&refreshed, user.Id).Error; err != nil {
		t.Fatalf("reload user: %v", err)
	}
	if refreshed.Quota != wantQuota {
		t.Fatalf("user quota changed after duplicate callback: %d != %d", refreshed.Quota, wantQuota)
	}

	// Recent bonus ticker masks username
	recent, err := GetRecentTopUpBonuses(5)
	if err != nil {
		t.Fatalf("GetRecentTopUpBonuses: %v", err)
	}
	if len(recent) != 1 || recent[0].MaskedUsername != "y***n" || recent[0].BonusQuota != bonusQuota {
		t.Fatalf("unexpected recent bonuses: %+v", recent)
	}

	// Wallet recharge records include bonus in quota_delta and expose bonus metadata
	records, total, err := GetUserWalletRechargeRecords(user.Id, WalletRecordSourceOnline, 1, 10)
	if err != nil {
		t.Fatalf("GetUserWalletRechargeRecords: %v", err)
	}
	if total != 1 || len(records) != 1 {
		t.Fatalf("expected 1 record, got total=%d len=%d", total, len(records))
	}
	wantDelta := int64(200*500000) + bonusQuota
	if records[0].QuotaDelta != wantDelta || records[0].BonusQuota != bonusQuota || records[0].BonusRate != 0.08 {
		t.Fatalf("unexpected wallet record: %+v", records[0])
	}
}
