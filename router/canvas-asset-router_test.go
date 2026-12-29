package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/gin-gonic/gin"
)

// newCanvasAssetTestEngine registers only the public asset route.
func newCanvasAssetTestEngine() *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	SetCanvasAssetRouter(engine)
	return engine
}

// storeTestCanvasAsset writes one asset into a temporary directory and returns its key.
func storeTestCanvasAsset(t *testing.T, payload []byte) string {
	t.Helper()
	t.Setenv(common.EnvCanvasAssetStorage, common.CanvasAssetStorageLocal)
	t.Setenv(common.EnvCanvasAssetDir, t.TempDir())
	t.Setenv(common.EnvCanvasAssetBaseURL, "")

	key, err := common.CanvasAssetKey(".png")
	if err != nil {
		t.Fatalf("CanvasAssetKey: %v", err)
	}
	if _, err := common.StoreCanvasAsset(context.Background(), key, payload, "image/png"); err != nil {
		t.Fatalf("StoreCanvasAsset: %v", err)
	}
	return key
}

func TestCanvasAssetRouteServesStoredFile(t *testing.T) {
	payload := []byte("png-bytes-for-the-router")
	key := storeTestCanvasAsset(t, payload)
	engine := newCanvasAssetTestEngine()

	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/canvas-assets/"+key, nil))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if got := recorder.Body.String(); got != string(payload) {
		t.Fatalf("body = %q, want %q", got, payload)
	}
	if got := recorder.Header().Get("Content-Type"); got != "image/png" {
		t.Fatalf("content-type = %q", got)
	}
	if got := recorder.Header().Get("Cache-Control"); got != "public, max-age=18000" {
		t.Fatalf("cache-control = %q", got)
	}
	if got := recorder.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("x-content-type-options = %q", got)
	}
}

func TestCanvasAssetRouteAnswers404ForUnknownOrInvalidKeys(t *testing.T) {
	storeTestCanvasAsset(t, []byte("x"))
	engine := newCanvasAssetTestEngine()

	for _, path := range []string{
		"/canvas-assets/2026/11/" + "0123456789abcdef0123456789abcdef" + ".png", // never stored
		"/canvas-assets/../../etc/passwd",
		"/canvas-assets/2026/11/short.png",
	} {
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if recorder.Code != http.StatusNotFound {
			t.Fatalf("%s: status = %d, want 404", path, recorder.Code)
		}
	}
}

func TestCanvasAssetRouteSupportsRangeRequests(t *testing.T) {
	payload := []byte("0123456789")
	key := storeTestCanvasAsset(t, payload)
	engine := newCanvasAssetTestEngine()

	request := httptest.NewRequest(http.MethodGet, "/canvas-assets/"+key, nil)
	request.Header.Set("Range", "bytes=2-5")
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusPartialContent {
		t.Fatalf("status = %d, want 206", recorder.Code)
	}
	if got := recorder.Body.String(); got != "2345" {
		t.Fatalf("body = %q, want %q", got, "2345")
	}
	if got := recorder.Header().Get("Content-Range"); got != "bytes 2-5/10" {
		t.Fatalf("content-range = %q", got)
	}
}

func TestCanvasAssetRouteSupportsHeadRequests(t *testing.T) {
	payload := []byte("0123456789")
	key := storeTestCanvasAsset(t, payload)
	engine := newCanvasAssetTestEngine()

	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodHead, "/canvas-assets/"+key, nil))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if recorder.Body.Len() != 0 {
		t.Fatalf("HEAD body len = %d, want 0", recorder.Body.Len())
	}
	if got := recorder.Header().Get("Content-Type"); got != "image/png" {
		t.Fatalf("content-type = %q, want image/png", got)
	}
	if got := recorder.Header().Get("Content-Length"); got != "10" {
		t.Fatalf("content-length = %q, want 10", got)
	}
}
