package aff_setting

import (
	"sync"
	"testing"
)

func TestAffSettingConcurrentAccess(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(2)
		go func(n int) {
			defer wg.Done()
			SetRebateEnabled(n%2 == 0)
			SetRebateRatio(n % 30)
			SetRebateFreezeDays(n % 30)
			SetPayoutCoolingHours(n % 48)
			SetRequirePaidInvitee(n%2 == 1)
			SetRebateDailyCapQuota(n * 100)
			SetWithdrawMinQuota(n * 50)
			SetWithdrawMethods("alipay,wechat")
			SetRebateEnabledAt(int64(n * 1000))
		}(i)
		go func() {
			defer wg.Done()
			_ = RebateEnabled()
			_ = RebateRatio()
			_ = RebateFreezeDays()
			_ = PayoutCoolingHours()
			_ = RequirePaidInvitee()
			_ = RebateDailyCapQuota()
			_ = WithdrawMinQuota()
			_ = WithdrawMethodEnabled(WithdrawMethodAlipay)
			methods := WithdrawMethods()
			if len(methods) > 0 {
				methods[0] = "tampered"
			}
			_ = RebateEnabledAt()
		}()
	}
	wg.Wait()

	SetWithdrawMethods("alipay")
	got := WithdrawMethods()
	got[0] = "evil"
	after := WithdrawMethods()
	if len(after) != 1 || after[0] != WithdrawMethodAlipay {
		t.Fatalf("expected defensive copy of withdrawMethods, got %v", after)
	}
}
