package common

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// canvasAssetTestDir points the local backend at a temporary directory.
func canvasAssetTestDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv(EnvCanvasAssetStorage, CanvasAssetStorageLocal)
	t.Setenv(EnvCanvasAssetDir, dir)
	t.Setenv(EnvCanvasAssetBaseURL, "")
	return dir
}

// canvasAssetTestKey builds a valid key with a fixed timestamp shape.
func canvasAssetTestKey(t *testing.T) string {
	t.Helper()
	key, err := CanvasAssetKey(".png")
	if err != nil {
		t.Fatalf("CanvasAssetKey: %v", err)
	}
	if !IsCanvasAssetKey(key) {
		t.Fatalf("generated key %q is not a valid canvas asset key", key)
	}
	return key
}

func TestStoreCanvasAssetWritesLocally(t *testing.T) {
	dir := canvasAssetTestDir(t)
	t.Setenv(EnvCanvasAssetBaseURL, "https://cdn.example.com/")
	key := canvasAssetTestKey(t)
	payload := []byte("canvas-bytes")

	url, err := StoreCanvasAsset(context.Background(), key, payload, "image/png")
	if err != nil {
		t.Fatalf("StoreCanvasAsset: %v", err)
	}
	wantURL := "https://cdn.example.com" + CanvasAssetURLPath + "/" + key
	if url != wantURL {
		t.Fatalf("url = %q, want %q", url, wantURL)
	}

	stored, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(key)))
	if err != nil {
		t.Fatalf("read stored asset: %v", err)
	}
	if string(stored) != string(payload) {
		t.Fatalf("stored bytes = %q, want %q", stored, payload)
	}
}

func TestStoreCanvasAssetFallsBackToRelativeURL(t *testing.T) {
	canvasAssetTestDir(t)
	key := canvasAssetTestKey(t)

	url, err := StoreCanvasAsset(context.Background(), key, []byte("x"), "image/png")
	if err != nil {
		t.Fatalf("StoreCanvasAsset: %v", err)
	}
	if !strings.HasPrefix(url, CanvasAssetURLPath+"/") {
		t.Fatalf("url = %q, want the %s prefix", url, CanvasAssetURLPath)
	}
}

func TestCanvasAssetRejectsTraversal(t *testing.T) {
	canvasAssetTestDir(t)

	keys := []string{
		"../../etc/passwd",
		"/etc/passwd",
		`a\b.png`,
		"2026/11/../2026/11/" + strings.Repeat("a", 32) + ".png",
		"2026/11/not-a-hex-key.png",
	}
	for _, key := range keys {
		if IsCanvasAssetKey(key) {
			t.Fatalf("key %q must not be accepted", key)
		}
		if _, err := CanvasAssetLocalPath(key); err == nil {
			t.Fatalf("CanvasAssetLocalPath(%q) must fail", key)
		}
		if _, err := StoreCanvasAsset(context.Background(), key, []byte("x"), "image/png"); err == nil {
			t.Fatalf("StoreCanvasAsset(%q) must fail", key)
		}
	}
}

func TestSweepCanvasAssetsRemovesOnlyExpiredFiles(t *testing.T) {
	dir := canvasAssetTestDir(t)
	now := time.Now()

	write := func(key string, age time.Duration) {
		full := filepath.Join(dir, filepath.FromSlash(key))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		stamp := now.Add(-age)
		if err := os.Chtimes(full, stamp, stamp); err != nil {
			t.Fatalf("chtimes: %v", err)
		}
	}

	oldest := canvasAssetTestKey(t)
	write(oldest, 10*time.Hour)
	older := canvasAssetTestKey(t)
	write(older, 8*time.Hour)
	fresh := canvasAssetTestKey(t)
	write(fresh, 30*time.Minute)

	stats := SweepCanvasAssets(context.Background(), now, 4*time.Hour)
	if stats.Scanned != 3 {
		t.Fatalf("scanned = %d, want 3", stats.Scanned)
	}
	if stats.Deleted != 2 {
		t.Fatalf("deleted = %d, want 2", stats.Deleted)
	}
	if stats.Failed != 0 {
		t.Fatalf("failed = %d, want 0", stats.Failed)
	}
	if got := stats.Earliest; got.IsZero() || now.Sub(got) < 9*time.Hour {
		t.Fatalf("earliest = %v, want the 10h old file", got)
	}

	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(fresh))); err != nil {
		t.Fatalf("fresh asset must survive: %v", err)
	}
	for _, key := range []string{oldest, older} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(key))); !os.IsNotExist(err) {
			t.Fatalf("expired asset %s must be gone, stat err = %v", key, err)
		}
	}
}

func TestCanvasAssetStorageSelection(t *testing.T) {
	t.Run("local is enabled by default", func(t *testing.T) {
		canvasAssetTestDir(t)
		if got := CanvasAssetStorage(); got != CanvasAssetStorageLocal {
			t.Fatalf("storage = %q, want local", got)
		}
		if !CanvasAssetStorageEnabled() {
			t.Fatal("local storage must be enabled")
		}
	})

	t.Run("cos without configuration is disabled", func(t *testing.T) {
		t.Setenv(EnvCanvasAssetStorage, CanvasAssetStorageCOS)
		for _, name := range []string{EnvCOSBucket, EnvCOSRegion, EnvCOSSecretID, EnvCOSSecretKey, EnvCOSPublicBase} {
			t.Setenv(name, "")
		}
		if got := CanvasAssetStorage(); got != CanvasAssetStorageCOS {
			t.Fatalf("storage = %q, want cos", got)
		}
		if CanvasAssetStorageEnabled() {
			t.Fatal("cos storage must be disabled without a configured bucket")
		}
	})
}

func TestCanvasAssetBaseFromRequestHonoursForwardedHeaders(t *testing.T) {
	request := &http.Request{
		Host:   "internal:3000",
		Header: http.Header{"X-Forwarded-Proto": []string{"https"}, "X-Forwarded-Host": []string{"ip.example.com"}},
	}
	if got := CanvasAssetBaseFromRequest(request); got != "https://ip.example.com" {
		t.Fatalf("forwarded base = %q", got)
	}

	plain := &http.Request{Host: "127.0.0.1:8411", Header: http.Header{}}
	if got := CanvasAssetBaseFromRequest(plain); got != "http://127.0.0.1:8411" {
		t.Fatalf("plain base = %q", got)
	}
}
