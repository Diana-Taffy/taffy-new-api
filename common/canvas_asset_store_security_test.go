package common

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCanvasAssetLocalDiskCapAndOrphanReap(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EnvCanvasAssetStorage, CanvasAssetStorageLocal)
	t.Setenv(EnvCanvasAssetDir, dir)
	t.Setenv(EnvCanvasAssetMaxDiskBytes, "1024")

	// Reset cached disk usage window.
	canvasDiskUsageMu.Lock()
	canvasDiskUsageDir = ""
	canvasDiskUsageAt = time.Time{}
	canvasDiskUsageSize.Store(0)
	canvasDiskUsageMu.Unlock()

	key1, err := CanvasAssetKey(".png")
	if err != nil {
		t.Fatalf("CanvasAssetKey: %v", err)
	}
	if _, _, err := StoreCanvasAssetReader(context.Background(), key1, bytes.NewReader(bytes.Repeat([]byte("a"), 700)), 4096, "image/png"); err != nil {
		t.Fatalf("first store failed: %v", err)
	}

	key2, err := CanvasAssetKey(".png")
	if err != nil {
		t.Fatalf("CanvasAssetKey: %v", err)
	}
	if _, _, err := StoreCanvasAssetReader(context.Background(), key2, bytes.NewReader(bytes.Repeat([]byte("b"), 500)), 4096, "image/png"); !errors.Is(err, ErrCanvasAssetDiskFull) {
		t.Fatalf("expected ErrCanvasAssetDiskFull, got %v", err)
	}

	// Verify sweep reaps stale .canvas-asset-* temp files (>= 30m) and keeps fresh ones.
	staleTemp := filepath.Join(dir, ".canvas-asset-stale")
	freshTemp := filepath.Join(dir, ".canvas-asset-fresh")
	if err := os.WriteFile(staleTemp, []byte("orphan"), 0o644); err != nil {
		t.Fatalf("write stale temp: %v", err)
	}
	if err := os.WriteFile(freshTemp, []byte("active"), 0o644); err != nil {
		t.Fatalf("write fresh temp: %v", err)
	}
	oldTime := time.Now().Add(-45 * time.Minute)
	if err := os.Chtimes(staleTemp, oldTime, oldTime); err != nil {
		t.Fatalf("chtimes stale temp: %v", err)
	}

	SweepCanvasAssets(context.Background(), time.Now(), 5*time.Hour)

	if _, err := os.Stat(staleTemp); !os.IsNotExist(err) {
		t.Fatalf("expected stale orphan temp file to be deleted, stat err=%v", err)
	}
	if _, err := os.Stat(freshTemp); err != nil {
		t.Fatalf("expected fresh temp file to remain, stat err=%v", err)
	}
}

func TestCanvasAssetBaseFromRequestSanitization(t *testing.T) {
	req, _ := http.NewRequest(http.MethodPost, "http://api.taffcloud.xyz/v1/canvas/assets", nil)
	req.Host = "api.taffcloud.xyz"
	req.Header.Set("X-Forwarded-Proto", "javascript")
	req.Header.Set("X-Forwarded-Host", "evil.com/path@bad")

	got := CanvasAssetBaseFromRequest(req)
	if got != "http://api.taffcloud.xyz" {
		t.Fatalf("expected sanitized fallback base http://api.taffcloud.xyz, got %q", got)
	}

	req2, _ := http.NewRequest(http.MethodPost, "http://internal/v1/canvas/assets", nil)
	req2.Host = "api.taffcloud.xyz"
	req2.Header.Set("X-Forwarded-Proto", "https")
	req2.Header.Set("X-Forwarded-Host", "ip.taffcloud.xyz")
	if got2 := CanvasAssetBaseFromRequest(req2); got2 != "https://ip.taffcloud.xyz" {
		t.Fatalf("expected https://ip.taffcloud.xyz, got %q", got2)
	}
}
