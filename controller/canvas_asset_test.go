package controller

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/gin-gonic/gin"
)

const (
	testPNG  = "\x89PNG\r\n\x1a\n" + "\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89"
	testJPEG = "\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00\xff\xd9"
	testWebP = "RIFF\x1a\x00\x00\x00WEBPVP8 \x0e\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"
)

func buildFTYPBox(major string, compatible ...string) []byte {
	size := 16 + 4*len(compatible)
	buf := make([]byte, size)
	buf[0] = byte(size >> 24)
	buf[1] = byte(size >> 16)
	buf[2] = byte(size >> 8)
	buf[3] = byte(size)
	copy(buf[4:8], "ftyp")
	copy(buf[8:12], major)
	for i, brand := range compatible {
		copy(buf[16+4*i:20+4*i], brand)
	}
	return buf
}

// enableAssetStorage configures fake object storage so the handler reaches the
// validation stage instead of answering 503.
func enableAssetStorage(t *testing.T) {
	t.Helper()
	t.Setenv(common.EnvCOSSecretID, "AKIDEXAMPLE")
	t.Setenv(common.EnvCOSSecretKey, "SECRETEXAMPLE")
	t.Setenv(common.EnvCOSBucket, "examplebucket-1250000000")
	t.Setenv(common.EnvCOSRegion, "ap-guangzhou")
	t.Setenv(common.EnvCOSPublicBase, "")
	t.Setenv(common.EnvCOSUploadPrefix, "canvas")
	t.Setenv(common.EnvCOSMaxBytes, "")
}

// postAsset posts one file to the upload handler the way the canvas does.
func postAsset(t *testing.T, filename string, contentType string, content []byte, field string) *httptest.ResponseRecorder {
	t.Helper()
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreatePart(map[string][]string{
		"Content-Disposition": {`form-data; name="` + field + `"; filename="` + filename + `"`},
		"Content-Type":        {contentType},
	})
	if err != nil {
		t.Fatalf("create part: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("write part: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Request = httptest.NewRequest(http.MethodPost, "/v1/canvas/assets", body)
	context.Request.Header.Set("Content-Type", writer.FormDataContentType())
	UploadCanvasAsset(context)
	return recorder
}

func TestUploadCanvasAssetDisabledWithoutStorage(t *testing.T) {
	t.Setenv(common.EnvCanvasAssetStorage, common.CanvasAssetStorageCOS)
	t.Setenv(common.EnvCOSSecretID, "")
	t.Setenv(common.EnvCOSSecretKey, "")

	recorder := postAsset(t, "a.png", "image/png", []byte(testPNG), "file")

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "storage_disabled") {
		t.Fatalf("body = %s", recorder.Body.String())
	}
}

func TestUploadCanvasAssetRequiresFileField(t *testing.T) {
	enableAssetStorage(t)

	recorder := postAsset(t, "a.png", "image/png", []byte(testPNG), "upload")

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
}

func TestUploadCanvasAssetRejectsOversizeUpload(t *testing.T) {
	enableAssetStorage(t)
	t.Setenv(common.EnvCOSMaxBytes, "16")

	recorder := postAsset(t, "a.png", "image/png", []byte(testPNG+strings.Repeat("x", 64)), "file")

	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "payload_too_large") {
		t.Fatalf("body = %s", recorder.Body.String())
	}
}

func TestUploadCanvasAssetRejectsEmptyFile(t *testing.T) {
	enableAssetStorage(t)

	recorder := postAsset(t, "a.png", "image/png", nil, "file")

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "empty_file") {
		t.Fatalf("body = %s", recorder.Body.String())
	}
}

func TestUploadCanvasAssetRejectsSVG(t *testing.T) {
	enableAssetStorage(t)

	recorder := postAsset(t, "a.svg", "image/svg+xml", []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), "file")

	if recorder.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("status = %d, want 415", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "unsupported_media_type") {
		t.Fatalf("body = %s", recorder.Body.String())
	}
}

func TestUploadCanvasAssetRejectsHTMLBehindAnImageType(t *testing.T) {
	enableAssetStorage(t)

	recorder := postAsset(t, "a.png", "image/png", []byte("<!DOCTYPE html><html><body>hi</body></html>"), "file")

	if recorder.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("status = %d, want 415", recorder.Code)
	}
}

func TestUploadCanvasAssetRejectsUnknownType(t *testing.T) {
	enableAssetStorage(t)

	recorder := postAsset(t, "a.exe", "application/x-msdownload", []byte("MZ\x90\x00"), "file")

	if recorder.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("status = %d, want 415", recorder.Code)
	}
}

func TestResolveReferenceAssetTypeUsesBytes(t *testing.T) {
	cases := []struct {
		name     string
		probe    []byte
		declared string
		wantMime string
		wantExt  string
		wantErr  bool
	}{
		{"real png", []byte(testPNG), "image/png", "image/png", ".png", false},
		{"real png without declaration", []byte(testPNG), "", "image/png", ".png", false},
		{"real png as octet-stream", []byte(testPNG), "application/octet-stream", "image/png", ".png", false},
		{"real png as binary/octet-stream", []byte(testPNG), "binary/octet-stream", "image/png", ".png", false},
		// Same-family image mismatches (e.g. a PNG or WebP saved with a .jpg extension)
		// are normalized to the sniffed bytes instead of failing with 415.
		{"png declared as jpeg", []byte(testPNG), "image/jpeg", "image/png", ".png", false},
		{"png declared as legacy pjpeg", []byte(testPNG), "image/pjpeg", "image/png", ".png", false},
		{"jpeg declared as png", []byte(testJPEG), "image/png", "image/jpeg", ".jpg", false},
		{"webp declared as jpeg", []byte(testWebP), "image/jpeg", "image/webp", ".webp", false},
		// Video / audio container mismatches and modern ISO BMFF brands.
		{"isom mp4 declared as quicktime", buildFTYPBox("isom", "iso2", "mp41"), "video/quicktime", "video/mp4", ".mp4", false},
		{"isom mp4 declared as application/mp4", buildFTYPBox("isom", "iso2", "mp41"), "application/mp4", "video/mp4", ".mp4", false},
		{"quicktime mov declared as mp4", buildFTYPBox("qt  ", "qt  "), "video/mp4", "video/quicktime", ".mov", false},
		{"m4a declared as video/mp4", buildFTYPBox("M4A ", "isom", "mp42"), "video/mp4", "audio/mp4", ".m4a", false},
		{"hevc hvc1 mp4", buildFTYPBox("hvc1", "isom", "mp41"), "video/mp4", "video/mp4", ".mp4", false},
		{"hevc hev1 mp4 without declaration", buildFTYPBox("hev1"), "", "video/mp4", ".mp4", false},
		{"av1 av01 mp4", buildFTYPBox("av01", "iso8"), "video/mp4", "video/mp4", ".mp4", false},
		{"mp4 with leading free atom", append([]byte{0, 0, 0, 8, 'f', 'r', 'e', 'e'}, buildFTYPBox("isom", "mp41")...), "video/mp4", "video/mp4", ".mp4", false},
		// Still-image ISO BMFF (HEIC/AVIF) must not be misclassified as MP4 even with isom compatible brand.
		{"heic with isom compatible brand rejected", buildFTYPBox("heic", "mif1", "isom"), "image/heic", "", "", true},
		// Cross-family and markup/non-media payloads are still strictly refused.
		{"png declared as video", []byte(testPNG), "video/mp4", "", "", true},
		{"png declared as svg", []byte(testPNG), "image/svg+xml", "", "", true},
		{"mp4 declared as text/plain", buildFTYPBox("isom", "mp41"), "text/plain", "", "", true},
		// An SVG without an XML declaration used to sniff as text/plain and slip
		// through when the client declared image/png.
		{"svg disguised as png", []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"></svg>`), "image/png", "", "", true},
		{"svg with xml declaration", []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"></svg>`), "image/png", "", "", true},
		{"html disguised as png", []byte("<!DOCTYPE html><html><body>hi</body></html>"), "image/png", "", "", true},
		{"plain text", []byte("hello world"), "image/png", "", "", true},
		{"windows executable", []byte("MZ\x90\x00"), "image/png", "", "", true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			mimeType, ext, err := resolveReferenceAssetType(testCase.probe, testCase.declared, false)
			if testCase.wantErr {
				if err == nil {
					t.Fatalf("resolveReferenceAssetType() = %q, %q, want an error", mimeType, ext)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveReferenceAssetType() error = %v", err)
			}
			if mimeType != testCase.wantMime || ext != testCase.wantExt {
				t.Fatalf("resolveReferenceAssetType() = %q, %q, want %q, %q", mimeType, ext, testCase.wantMime, testCase.wantExt)
			}
		})
	}
}

func TestUploadCanvasAssetRejectsSVGDisguisedAsPNG(t *testing.T) {
	enableAssetStorage(t)

	// No XML declaration: http.DetectContentType used to call this text/plain, so a
	// declared image/png was trusted and the SVG was stored as a PNG.
	recorder := postAsset(t, "a.png", "image/png", []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"></svg>`), "file")

	if recorder.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("status = %d, want 415", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "unsupported_media_type") {
		t.Fatalf("body = %s", recorder.Body.String())
	}
}

func TestUploadCanvasAssetStoresByDetectedType(t *testing.T) {
	enableAssetStorage(t)
	t.Setenv(common.EnvCanvasAssetStorage, common.CanvasAssetStorageLocal)
	t.Setenv(common.EnvCanvasAssetDir, t.TempDir())

	// A whitelisted filename must not decide the stored extension: real PNG bytes
	// called payload.html are stored as .png from the detected type.
	recorder := postAsset(t, "payload.html", "image/png", []byte(testPNG), "file")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var payload struct {
		Success bool
		Data    struct{ URL, Key, Mime string }
	}
	if err := common.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !payload.Success || payload.Data.Mime != "image/png" {
		t.Fatalf("payload = %+v", payload)
	}
	if !strings.HasSuffix(payload.Data.Key, ".png") {
		t.Fatalf("key = %q, want an extension taken from the detected type", payload.Data.Key)
	}
}

func TestUploadCanvasAssetNormalizesMismatchedDeclaredMimeToSniffedType(t *testing.T) {
	enableAssetStorage(t)
	t.Setenv(common.EnvCanvasAssetStorage, common.CanvasAssetStorageLocal)
	t.Setenv(common.EnvCanvasAssetDir, t.TempDir())

	// Simulates a real PNG file saved with a .jpg extension (Edge sends image/jpeg)
	// and a real HEVC MP4 declared as video/quicktime.
	for _, tc := range []struct {
		name     string
		filename string
		declared string
		content  []byte
		wantMime string
		wantExt  string
	}{
		{"png as jpeg", "photo.jpg", "image/jpeg", []byte(testPNG), "image/png", ".png"},
		{"hevc mp4 as quicktime", "clip.mov", "video/quicktime", buildFTYPBox("hvc1", "isom", "mp41"), "video/mp4", ".mp4"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := postAsset(t, tc.filename, tc.declared, tc.content, "file")
			if recorder.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
			}
			var payload struct {
				Success bool
				Data    struct {
					URL, Key, Mime string
					Size           int64
				}
			}
			if err := common.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if !payload.Success || payload.Data.Mime != tc.wantMime || !strings.HasSuffix(payload.Data.Key, tc.wantExt) {
				t.Fatalf("payload = %+v, want mime=%s ext=%s", payload, tc.wantMime, tc.wantExt)
			}
			if payload.Data.Size != int64(len(tc.content)) {
				t.Fatalf("size = %d, want %d", payload.Data.Size, len(tc.content))
			}
		})
	}
}

func TestCanvasAssetMimeRejectsMarkup(t *testing.T) {
	if canvasAssetMimeAllowed("image/svg+xml") {
		t.Fatal("svg must never be accepted")
	}
	if canvasAssetMimeAllowed("text/html") {
		t.Fatal("html must never be accepted")
	}
	if !canvasAssetMimeAllowed("image/png; charset=binary") {
		t.Fatal("image/png must be accepted")
	}
	if canvasAssetMimeAllowed("application/octet-stream") {
		t.Fatal("a generic binary type must be resolved by the sniffer, not accepted blindly")
	}
}
