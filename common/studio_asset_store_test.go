package common

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// studioAssetTestEnv points the local backend at a temporary directory.
func studioAssetTestEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv(EnvCanvasAssetStorage, CanvasAssetStorageLocal)
	t.Setenv(EnvCanvasAssetDir, dir)
	t.Setenv(EnvCanvasAssetBaseURL, "")
	return dir
}

// The local backend keeps studio references below the canvas root, so the key carries a
// leading segment that the shared pattern has to accept.
func TestStudioAssetKeyShape(t *testing.T) {
	studioAssetTestEnv(t)

	key, err := StudioAssetKey("png")
	if err != nil {
		t.Fatalf("StudioAssetKey: %v", err)
	}
	if !strings.HasPrefix(key, studioAssetKeySegment+"/") {
		t.Fatalf("studio key %q does not start with %q", key, studioAssetKeySegment+"/")
	}
	if !strings.HasSuffix(key, ".png") {
		t.Fatalf("studio key %q lost its extension", key)
	}
	if !IsCanvasAssetKey(key) {
		t.Fatalf("studio key %q is rejected by the shared pattern", key)
	}
}

// A canvas key must keep matching: the pattern only added an optional prefix.
func TestCanvasKeyStillMatchesAfterStudioSegment(t *testing.T) {
	studioAssetTestEnv(t)

	key, err := CanvasAssetKey(".jpg")
	if err != nil {
		t.Fatalf("CanvasAssetKey: %v", err)
	}
	if strings.HasPrefix(key, studioAssetKeySegment+"/") {
		t.Fatalf("canvas key %q must not carry the studio segment", key)
	}
	if !IsCanvasAssetKey(key) {
		t.Fatalf("canvas key %q no longer matches", key)
	}
}

func TestStudioAssetStorageEnabledLocal(t *testing.T) {
	studioAssetTestEnv(t)
	if !StudioAssetStorageEnabled() {
		t.Fatal("local storage should accept studio references")
	}
}

func TestStoreStudioAssetLocalWritesFileAndURL(t *testing.T) {
	dir := studioAssetTestEnv(t)
	t.Setenv(EnvCanvasAssetBaseURL, "https://cdn.example.com/")
	payload := []byte("studio-bytes")

	key, publicURL, err := StoreStudioAsset(context.Background(), ".png", payload, "image/png")
	if err != nil {
		t.Fatalf("StoreStudioAsset: %v", err)
	}
	if want := "https://cdn.example.com" + CanvasAssetURLPath + "/" + key; publicURL != want {
		t.Fatalf("public URL = %q, want %q", publicURL, want)
	}

	stored, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(key)))
	if err != nil {
		t.Fatalf("read stored studio asset: %v", err)
	}
	if string(stored) != string(payload) {
		t.Fatalf("stored bytes = %q, want %q", stored, payload)
	}
}

// The request-derived base is what a server without CANVAS_ASSET_BASE_URL advertises.
func TestStoreStudioAssetUsesRequestBase(t *testing.T) {
	studioAssetTestEnv(t)

	ctx := WithCanvasAssetBaseURL(context.Background(), "https://ip.example.com")
	key, publicURL, err := StoreStudioAsset(ctx, "webp", []byte("x"), "image/webp")
	if err != nil {
		t.Fatalf("StoreStudioAsset: %v", err)
	}
	if want := "https://ip.example.com" + CanvasAssetURLPath + "/" + key; publicURL != want {
		t.Fatalf("public URL = %q, want %q", publicURL, want)
	}
}

func TestStoreStudioAssetRejectsUnknownExtension(t *testing.T) {
	studioAssetTestEnv(t)

	if _, _, err := StoreStudioAsset(context.Background(), ".exe", []byte("x"), "application/octet-stream"); err == nil {
		t.Fatal("expected an error for an unsupported extension")
	}
}

// Studio files live in the canvas tree, so the canvas sweep is what removes them.
func TestSweepRemovesExpiredStudioAssets(t *testing.T) {
	dir := studioAssetTestEnv(t)

	key, _, err := StoreStudioAsset(context.Background(), ".png", []byte("old"), "image/png")
	if err != nil {
		t.Fatalf("StoreStudioAsset: %v", err)
	}
	path := filepath.Join(dir, filepath.FromSlash(key))
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatalf("age the studio asset: %v", err)
	}

	stats := SweepCanvasAssets(context.Background(), time.Now(), time.Hour)
	if stats.Deleted < 1 {
		t.Fatalf("sweep deleted %d files, want at least the studio asset", stats.Deleted)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("studio asset still present after sweep: %v", err)
	}
}

// A studio key must not be reachable outside the asset root.
func TestStudioKeyStaysInsideRoot(t *testing.T) {
	studioAssetTestEnv(t)

	if _, err := CanvasAssetLocalPath("studio/../../etc/passwd"); err == nil {
		t.Fatal("expected traversal to be rejected")
	}
}
