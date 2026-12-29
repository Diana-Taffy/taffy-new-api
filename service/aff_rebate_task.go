package service

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/aff_setting"

	"github.com/bytedance/gopkg/util/gopool"
)

// The invitation rebate settlement runs often enough to feel live and rarely
// enough to stay cheap: it walks the invitee cursors, not the request path.
const (
	affRebateTickInterval = 10 * time.Minute
	affRebateBatchSize    = 500
)

var (
	affRebateTaskOnce    sync.Once
	affRebateTaskRunning atomic.Bool
)

// StartAffRebateTask launches the invitation consumption rebate settlement.
// Only the master node runs it: the cursor update is not safe to race between
// nodes even though each record insertion is transactional.
func StartAffRebateTask() {
	affRebateTaskOnce.Do(func() {
		if !common.IsMasterNode {
			return
		}
		gopool.Go(func() {
			logger.LogInfo(context.Background(), common.LogText("aff rebate task started: tick=%s", affRebateTickInterval))
			ticker := time.NewTicker(affRebateTickInterval)
			defer ticker.Stop()

			runAffRebateOnce()
			for range ticker.C {
				runAffRebateOnce()
			}
		})
	})
}

// runAffRebateOnce performs one settlement pass. The process-wide flag prevents
// a slow pass from overlapping the next tick.
func runAffRebateOnce() {
	if !affRebateTaskRunning.CompareAndSwap(false, true) {
		return
	}
	defer affRebateTaskRunning.Store(false)

	ctx := context.Background()
	now := common.GetTimestamp()
	// Stamp the enable time before the first pass so invitees that already
	// existed are not rewarded for consumption from before the switch.
	if _, err := model.EnsureAffRebateEnabledAt(now); err != nil {
		logger.LogWarn(ctx, common.LogText("aff rebate enable timestamp could not be stored: %v", err))
	}
	stats, err := model.RunAffRebateSettlement(now, affRebateBatchSize)
	if err != nil {
		logger.LogWarn(ctx, common.LogText("aff rebate settlement failed: %v", err))
		return
	}
	if stats.RebatesCreated == 0 && stats.ClawedBack == 0 && stats.UnfrozenRecords == 0 && stats.CancelledRecords == 0 {
		return
	}
	logger.LogInfo(ctx, common.LogText(
		"aff rebate settlement: scanned=%d created=%d clawed_back=%d unfrozen=%d cancelled=%d skipped=%d ratio=%d freeze_days=%d",
		stats.Scanned, stats.RebatesCreated, stats.ClawedBack, stats.UnfrozenRecords,
		stats.CancelledRecords, stats.Skipped, aff_setting.RebateRatio(), aff_setting.RebateFreezeDays()))
}
