package common

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	cosTestSecretID  = "AKIDEXAMPLE"
	cosTestSecretKey = "SECRETEXAMPLE"
	cosTestBucket    = "examplebucket-1250000000"
	cosTestRegion    = "ap-guangzhou"
)

// enableTestCOSStorage points the storage configuration at a fake bucket.
func enableTestCOSStorage(t *testing.T) {
	t.Helper()
	t.Setenv(EnvCOSSecretID, cosTestSecretID)
	t.Setenv(EnvCOSSecretKey, cosTestSecretKey)
	t.Setenv(EnvCOSBucket, cosTestBucket)
	t.Setenv(EnvCOSRegion, cosTestRegion)
	t.Setenv(EnvCOSPublicBase, "")
	t.Setenv(EnvCOSUploadPrefix, "canvas")
	t.Setenv(EnvCOSMaxBytes, "")
}

// TestCOSSignatureMatchesReference pins the v5 signature against a fixed timestamp.
//
// The expected strings were produced by an independent implementation of the documented
// algorithm that was verified against the live bucket, so this test fails if the request
// description, the key derivation or the header layout ever drifts.
func TestCOSSignatureMatchesReference(t *testing.T) {
	signer := cosSigner{
		secretID:  cosTestSecretID,
		secretKey: cosTestSecretKey,
		host:      cosTestBucket + ".cos." + cosTestRegion + ".myqcloud.com",
	}
	const keyTime = "1700000000;1700000900"
	const path = "/canvas/2024/01/abc.png"

	wantHTTPString := "put\n" + path + "\n\nhost=examplebucket-1250000000.cos.ap-guangzhou.myqcloud.com\n"
	if got := signer.httpString("PUT", path, ""); got != wantHTTPString {
		t.Fatalf("httpString = %q, want %q", got, wantHTTPString)
	}

	wantStringToSign := "sha1\n" + keyTime + "\n30250dcbea233282d64640b5ea7d9aa4aef27099\n"
	if got := signer.stringToSign("PUT", path, "", keyTime); got != wantStringToSign {
		t.Fatalf("stringToSign = %q, want %q", got, wantStringToSign)
	}

	if got := string(signer.signKey(keyTime)); got != "3c72b217c463f7bb8f0bb34e03ca90b7064c6272" {
		t.Fatalf("signKey = %q", got)
	}

	wantAuth := "q-sign-algorithm=sha1" +
		"&q-ak=AKIDEXAMPLE" +
		"&q-sign-time=1700000000;1700000900" +
		"&q-key-time=1700000000;1700000900" +
		"&q-header-list=host" +
		"&q-url-param-list=" +
		"&q-signature=35f2b72f2dde2e3f8ecda149d2a1ebffefc83642"
	if got := signer.authorization("PUT", path, nil, keyTime); got != wantAuth {
		t.Fatalf("authorization = %q, want %q", got, wantAuth)
	}
}

func TestCOSSignatureWindowIsFifteenMinutes(t *testing.T) {
	signer := cosSigner{secretID: "id", secretKey: "key", host: "bucket.cos.region.myqcloud.com"}
	if got := signer.keyTime(time.Unix(1700000000, 0)); got != "1700000000;1700000900" {
		t.Fatalf("keyTime = %q", got)
	}
}

func TestCOSDisabledWithoutCredentials(t *testing.T) {
	t.Setenv(EnvCOSSecretID, "")
	t.Setenv(EnvCOSSecretKey, "")
	t.Setenv(EnvCOSBucket, cosTestBucket)
	t.Setenv(EnvCOSRegion, cosTestRegion)
	if COSEnabled() {
		t.Fatal("storage must stay disabled without credentials")
	}

	enableTestCOSStorage(t)
	if !COSEnabled() {
		t.Fatal("storage must be enabled with full credentials")
	}
}

func TestCOSMaxUploadBytesFallsBackToDefault(t *testing.T) {
	t.Setenv(EnvCOSMaxBytes, "")
	if got := COSMaxUploadBytes(); got != defaultCOSMaxBytes {
		t.Fatalf("max bytes = %d, want %d", got, defaultCOSMaxBytes)
	}

	t.Setenv(EnvCOSMaxBytes, "1024")
	if got := COSMaxUploadBytes(); got != 1024 {
		t.Fatalf("max bytes = %d, want 1024", got)
	}

	t.Setenv(EnvCOSMaxBytes, "not-a-number")
	if got := COSMaxUploadBytes(); got != defaultCOSMaxBytes {
		t.Fatalf("max bytes = %d, want the default %d", got, defaultCOSMaxBytes)
	}
}

func TestCOSObjectKeyFormat(t *testing.T) {
	enableTestCOSStorage(t)

	key, err := COSObjectKey(".png")
	if err != nil {
		t.Fatalf("COSObjectKey: %v", err)
	}
	if !regexp.MustCompile(`^canvas/\d{4}/\d{2}/[0-9a-f]{32}\.png$`).MatchString(key) {
		t.Fatalf("object key %q does not match the documented layout", key)
	}

	second, err := COSObjectKey(".png")
	if err != nil {
		t.Fatalf("COSObjectKey: %v", err)
	}
	if key == second {
		t.Fatal("object keys must not repeat")
	}
}

func TestCOSPublicURLUsesConfiguredBase(t *testing.T) {
	enableTestCOSStorage(t)
	t.Setenv(EnvCOSPublicBase, "https://cdn.example.com/")
	if got := COSPublicURL("/canvas/x.png"); got != "https://cdn.example.com/canvas/x.png" {
		t.Fatalf("public url = %q", got)
	}

	t.Setenv(EnvCOSPublicBase, "")
	if got := COSPublicURL("canvas/x.png"); got != "https://examplebucket-1250000000.cos.ap-guangzhou.myqcloud.com/canvas/x.png" {
		t.Fatalf("public url = %q", got)
	}
}

func TestCOSUploadRejectsMissingConfiguration(t *testing.T) {
	t.Setenv(EnvCOSSecretID, "")
	t.Setenv(EnvCOSSecretKey, "")
	if _, err := UploadCOSObject(t.Context(), "canvas/x.png", []byte("x"), "image/png"); err == nil {
		t.Fatal("upload must fail when storage is not configured")
	}
}

// TestCOSCanonicalQueryOrder pins the parameter layout of a listing request: the signature
// requires the query and the `q-url-param-list` to be sorted by name (marker, max-keys, prefix).
func TestCOSCanonicalQueryOrder(t *testing.T) {
	params := cosListParams("canvas/", "canvas/2026/10/abc.png", 1000)

	query, paramList := canonicalQuery(params)
	if want := "marker=canvas%2F2026%2F10%2Fabc.png&max-keys=1000&prefix=canvas%2F"; query != want {
		t.Fatalf("query = %q, want %q", query, want)
	}
	if paramList != "marker;max-keys;prefix" {
		t.Fatalf("param list = %q", paramList)
	}

	signer := cosSigner{secretID: "id", secretKey: "key", host: "bucket.cos.region.myqcloud.com"}
	wantHTTPString := "get\n/\n" + query + "\nhost=bucket.cos.region.myqcloud.com\n"
	if got := signer.httpString("GET", "/", query); got != wantHTTPString {
		t.Fatalf("httpString = %q, want %q", got, wantHTTPString)
	}

	auth := signer.authorization("GET", "/", params, "1700000000;1700000900")
	if !strings.Contains(auth, "&q-url-param-list=marker;max-keys;prefix&") {
		t.Fatalf("authorization does not list the query parameters: %q", auth)
	}
}

func TestCOSAssetKeyShape(t *testing.T) {
	enableTestCOSStorage(t)

	valid := "canvas/2026/10/0123456789abcdef0123456789abcdef.png"
	if !IsCOSCanvasAssetKey(valid) {
		t.Fatalf("%q must be recognised as a canvas asset", valid)
	}

	invalid := []string{
		"canvas/2026/10/0123456789ABCDEF0123456789ABCDEF.png", // uppercase hex
		"canvas/2026/10/0123456789abcdef0123456789abcdef.exe", // not whitelisted
		"canvas/2026/1/0123456789abcdef0123456789abcdef.png",  // month not padded
		"canvas/2026/10/0123456789abcdef.png",                 // short random part
		"canvas/2026/10/0123456789abcdef0123456789abcdef",     // no extension
		"other/2026/10/0123456789abcdef0123456789abcdef.png",  // different prefix
		"canvas/2026/10/nested/0123456789abcdef0123456789abcdef.png",
		"canvas-assets/2026/10/0123456789abcdef0123456789abcdef.png",
	}
	for _, key := range invalid {
		if IsCOSCanvasAssetKey(key) {
			t.Fatalf("%q must never be treated as a canvas asset", key)
		}
	}
}

func TestStudioCOSStorageAndCleanupIsolation(t *testing.T) {
	enableTestCOSStorage(t)
	t.Setenv(EnvStudioCOSUploadPrefix, "references/studio")
	t.Setenv(EnvCOSAssetTTLHours, "0")
	t.Setenv(EnvCOSPublicBase, "https://cdn.example.com/")
	// The studio follows CANVAS_ASSET_STORAGE now: with the COS backend selected, the
	// prefix isolation below is what decides whether studio uploads are accepted.
	t.Setenv(EnvCanvasAssetStorage, CanvasAssetStorageCOS)

	now := time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)
	const studioExpired = "references/studio/2026/10/ref-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.png"
	const studioFresh = "references/studio/2026/10/ref-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb.png"
	const foreignStudio = "references/studio/2026/10/cccccccccccccccccccccccccccccccc.png"
	const canvasFresh = "canvas/2026/10/dddddddddddddddddddddddddddddddd.png"
	const studioNamedInCanvas = "canvas/2026/10/ref-eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee.png"
	modified := map[string]time.Time{
		studioExpired:       now.Add(-5 * time.Hour),
		studioFresh:         now.Add(-5*time.Hour + time.Second),
		foreignStudio:       now.Add(-24 * time.Hour),
		canvasFresh:         now.Add(-time.Second),
		studioNamedInCanvas: now.Add(-24 * time.Hour),
	}
	type operation struct{ method, target string }
	var operations []operation
	var operationsMu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.NotEmpty(t, r.Header.Get("Authorization"))
		operationsMu.Lock()
		defer operationsMu.Unlock()
		switch r.Method {
		case http.MethodPut:
			assert.Equal(t, "image/png", r.Header.Get("Content-Type"))
			assert.Equal(t, "no-store", r.Header.Get("Cache-Control"))
			operations = append(operations, operation{r.Method, strings.TrimPrefix(r.URL.Path, "/")})
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			operations = append(operations, operation{r.Method, r.URL.Query().Get("prefix")})
			// Deliberately include mixed keys to verify the delete filter independently of listing.
			_, _ = fmt.Fprint(w, "<ListBucketResult>")
			for key, date := range modified {
				_, _ = fmt.Fprintf(w, "<Contents><Key>%s</Key><LastModified>%s</LastModified></Contents>", key, date.Format(time.RFC3339))
			}
			_, _ = fmt.Fprint(w, "</ListBucketResult>")
		case http.MethodDelete:
			operations = append(operations, operation{r.Method, strings.TrimPrefix(r.URL.Path, "/")})
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "unexpected method", http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(server.Close)
	originalEndpoint := cosEndpointBase
	cosEndpointBase = func(cosSetting) string { return server.URL }
	t.Cleanup(func() { cosEndpointBase = originalEndpoint })

	require.True(t, StudioAssetStorageEnabled())
	key, publicURL, err := StoreStudioAsset(t.Context(), ".png", []byte("test"), "image/png")
	require.NoError(t, err)
	assert.Regexp(t, `^references/studio/\d{4}/\d{2}/ref-[a-f0-9]{32}\.png$`, key)
	assert.Equal(t, "https://cdn.example.com/"+key, publicURL)
	assert.False(t, IsCOSCanvasAssetKey(key))
	assert.Equal(t, 1, RunStudioCOSAssetCleanupOnce(t.Context(), now).Deleted)
	assert.Equal(t, 1, RunCOSAssetCleanupOnce(t.Context(), now).Deleted)
	operationsMu.Lock()
	assert.Equal(t, []operation{
		{http.MethodPut, key},
		{http.MethodGet, "references/studio/"},
		{http.MethodDelete, studioExpired},
		{http.MethodGet, "canvas/"},
		{http.MethodDelete, canvasFresh},
	}, operations)
	operationsMu.Unlock()

	for _, prefix := range []string{"canvas", "canvas/studio", "reference/../studio", "studio//references"} {
		t.Setenv(EnvStudioCOSUploadPrefix, prefix)
		assert.False(t, StudioAssetStorageEnabled(), prefix)
		assert.Zero(t, RunStudioCOSAssetCleanupOnce(t.Context(), now).Scanned, prefix)
	}
	t.Setenv(EnvCOSUploadPrefix, "references/studio/canvas")
	t.Setenv(EnvStudioCOSUploadPrefix, "references/studio")
	assert.False(t, StudioAssetStorageEnabled())
}

func TestCOSAssetTTLFromEnvironment(t *testing.T) {
	t.Setenv(EnvCOSAssetTTLHours, "")
	if got := cosAssetTTL(); got != defaultCOSAssetTTL {
		t.Fatalf("ttl = %s, want %s", got, defaultCOSAssetTTL)
	}
	t.Setenv(EnvCOSAssetTTLHours, "5")
	if got := cosAssetTTL(); got != 5*time.Hour {
		t.Fatalf("ttl = %s, want 5h", got)
	}
	t.Setenv(EnvCOSAssetTTLHours, "0")
	if got := cosAssetTTL(); got != 0 {
		t.Fatalf("ttl = %s, want 0", got)
	}

	t.Setenv(EnvCOSCleanupIntervalMinutes, "")
	if got := COSCleanupInterval(); got != defaultCOSCleanupInterval {
		t.Fatalf("interval = %s, want %s", got, defaultCOSCleanupInterval)
	}
	t.Setenv(EnvCOSCleanupIntervalMinutes, "1")
	if got := COSCleanupInterval(); got != time.Minute {
		t.Fatalf("interval = %s, want 1m", got)
	}
}

// TestCOSCleanupSweepPagination drives the whole sweep against a fake bucket: it must follow
// the marker, delete only expired canvas assets, and keep the counters straight.
func TestCOSCleanupSweepPagination(t *testing.T) {
	enableTestCOSStorage(t)
	t.Setenv(EnvCOSAssetTTLHours, "5")

	now := time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)
	expired := now.Add(-6 * time.Hour).Format(time.RFC3339)
	fresh := now.Add(-1 * time.Hour).Format(time.RFC3339)
	oldest := now.Add(-7 * time.Hour).Format(time.RFC3339)

	validA := "canvas/2026/10/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.png"
	validB := "canvas/2026/10/bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb.png"
	validC := "canvas/2026/10/cccccccccccccccccccccccccccccccc.mp4"
	foreign := "other/2026/10/dddddddddddddddddddddddddddddddd.png"
	malformed := "canvas/2026/10/short.png"

	pageOne := `<?xml version="1.0" encoding="UTF-8"?>
<ListBucketResult>
  <IsTruncated>true</IsTruncated>
  <NextMarker>` + malformed + `</NextMarker>
  <Contents><Key>` + validA + `</Key><LastModified>` + expired + `</LastModified><Size>70</Size></Contents>
  <Contents><Key>` + validB + `</Key><LastModified>` + fresh + `</LastModified><Size>70</Size></Contents>
  <Contents><Key>` + foreign + `</Key><LastModified>` + expired + `</LastModified><Size>70</Size></Contents>
  <Contents><Key>` + malformed + `</Key><LastModified>` + expired + `</LastModified><Size>70</Size></Contents>
</ListBucketResult>`
	pageTwo := `<?xml version="1.0" encoding="UTF-8"?>
<ListBucketResult>
  <IsTruncated>false</IsTruncated>
  <Contents><Key>` + validC + `</Key><LastModified>` + oldest + `</LastModified><Size>70</Size></Contents>
</ListBucketResult>`

	var deleted []string
	var listedMarkers []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			deleted = append(deleted, strings.TrimPrefix(r.URL.Path, "/"))
			w.WriteHeader(http.StatusNoContent)
			return
		}
		marker := r.URL.Query().Get("marker")
		listedMarkers = append(listedMarkers, marker)
		if marker == "" {
			_, _ = w.Write([]byte(pageOne))
			return
		}
		_, _ = w.Write([]byte(pageTwo))
	}))
	defer server.Close()

	originalEndpoint := cosEndpointBase
	cosEndpointBase = func(cosSetting) string { return server.URL }
	defer func() { cosEndpointBase = originalEndpoint }()

	stats := RunCOSAssetCleanupOnce(context.Background(), now)

	if stats.Scanned != 5 {
		t.Fatalf("scanned = %d, want 5", stats.Scanned)
	}
	if stats.Deleted != 2 {
		t.Fatalf("deleted = %d, want 2 (%v)", stats.Deleted, deleted)
	}
	if stats.Failed != 0 {
		t.Fatalf("failed = %d, want 0", stats.Failed)
	}
	if !stats.Earliest.Equal(now.Add(-7 * time.Hour)) {
		t.Fatalf("earliest = %s, want %s", stats.Earliest, now.Add(-7*time.Hour))
	}
	if len(listedMarkers) != 2 || listedMarkers[0] != "" || listedMarkers[1] != malformed {
		t.Fatalf("markers = %v", listedMarkers)
	}

	sortedDeleted := append([]string(nil), deleted...)
	sort.Strings(sortedDeleted)
	if strings.Join(sortedDeleted, ",") != strings.Join([]string{validA, validC}, ",") {
		t.Fatalf("deleted keys = %v, want only the expired canvas assets", sortedDeleted)
	}
}

func TestCOSCleanupFailureDoesNotPanic(t *testing.T) {
	enableTestCOSStorage(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer server.Close()

	originalEndpoint := cosEndpointBase
	cosEndpointBase = func(cosSetting) string { return server.URL }
	defer func() { cosEndpointBase = originalEndpoint }()

	stats := RunCOSAssetCleanupOnce(context.Background(), time.Now())
	if stats.Scanned != 0 || stats.Deleted != 0 {
		t.Fatalf("a failing listing must not delete anything: %+v", stats)
	}
}
