package service

import (
	"context"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"

	"github.com/bytedance/gopkg/util/gopool"
)

// Canvas assets are short-lived: the canvas re-uploads every reference before a generation
// request, so nothing needs to stay for long. This task removes the expired assets once per
// interval; the storage backend decides where they live (local disk or object storage).
//
// The interval and the time-to-live come from the environment
// (`COS_CLEANUP_INTERVAL_MINUTES`, `COS_ASSET_TTL_HOURS`), so an operator can tune them
// without a rebuild.

var canvasAssetCleanupOnce sync.Once

// StartCanvasAssetCleanupTask starts the periodic sweep. It is a no-op when asset storage is
// unavailable, and it only runs on the master node so a multi-node deployment does not sweep
// the same storage several times.
func StartCanvasAssetCleanupTask() {
	canvasAssetCleanupOnce.Do(func() {
		if !common.CanvasAssetStorageEnabled() {
			return
		}
		if !common.IsMasterNode {
			return
		}
		gopool.Go(func() {
			interval := common.COSCleanupInterval()
			logger.LogInfo(context.Background(), common.LogText("canvas asset cleanup task started: interval=%s", interval))
			ticker := time.NewTicker(interval)
			defer ticker.Stop()

			for range ticker.C {
				runCanvasAssetCleanupOnce()
			}
		})
	})
}

var studioAssetCleanupOnce sync.Once

// StartStudioAssetCleanupTask sweeps the dedicated COS prefix on the master node.
//
// The local backend keeps studio references inside the canvas tree, so the canvas sweep
// already covers them; only the separate COS prefix needs its own ticker.
func StartStudioAssetCleanupTask() {
	studioAssetCleanupOnce.Do(func() {
		if !common.IsMasterNode {
			return
		}
		if common.CanvasAssetStorage() != common.CanvasAssetStorageCOS {
			return
		}
		if !common.StudioAssetStorageEnabled() {
			return
		}
		gopool.Go(func() {
			ticker := time.NewTicker(10 * time.Minute)
			defer ticker.Stop()
			for range ticker.C {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
				stats := common.RunStudioCOSAssetCleanupOnce(ctx, time.Now())
				cancel()
				logger.LogInfo(context.Background(), common.LogText(
					"studio asset cleanup finished: scanned=%d deleted=%d failed=%d oldest=%s",
					stats.Scanned, stats.Deleted, stats.Failed, formatCleanupTimestamp(stats.Earliest)))
			}
		})
	})
}

// runCanvasAssetCleanupOnce performs one sweep and logs a single summary line.
//
// The line carries counts and the oldest timestamp only: never keys and never credentials.
func runCanvasAssetCleanupOnce() {
	// A sweep of a large bucket can take a while; bound it so the next tick is not starved.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	stats := common.SweepCanvasAssets(ctx, time.Now(), common.CanvasAssetTTL())
	logger.LogInfo(context.Background(), common.LogText(
		"canvas asset cleanup finished: scanned=%d deleted=%d failed=%d oldest=%s",
		stats.Scanned, stats.Deleted, stats.Failed, formatCleanupTimestamp(stats.Earliest)))
}

// formatCleanupTimestamp renders the oldest object timestamp, or a dash when nothing was scanned.
func formatCleanupTimestamp(value time.Time) string {
	if value.IsZero() {
		return "-"
	}
	return value.UTC().Format(time.RFC3339)
}
