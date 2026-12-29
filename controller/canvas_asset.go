package controller

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/types"

	"github.com/gabriel-vasile/mimetype"
	"github.com/gin-gonic/gin"
)

type uploadByteSample struct {
	at    time.Time
	bytes int64
}

var (
	assetUploadByteQuotaMu sync.Mutex
	assetUploadByteHistory = make(map[int][]uploadByteSample)
)

func userHourlyUploadBytes(userID int, now time.Time) int64 {
	if userID <= 0 {
		return 0
	}
	cutoff := now.Add(-time.Hour)
	assetUploadByteQuotaMu.Lock()
	defer assetUploadByteQuotaMu.Unlock()
	samples := assetUploadByteHistory[userID]
	kept := samples[:0]
	var total int64
	for _, s := range samples {
		if s.at.After(cutoff) {
			kept = append(kept, s)
			total += s.bytes
		}
	}
	if len(kept) == 0 {
		delete(assetUploadByteHistory, userID)
	} else {
		assetUploadByteHistory[userID] = kept
	}
	return total
}

func recordUserUploadBytes(userID int, n int64, now time.Time) {
	if userID <= 0 || n <= 0 {
		return
	}
	cutoff := now.Add(-time.Hour)
	assetUploadByteQuotaMu.Lock()
	defer assetUploadByteQuotaMu.Unlock()
	samples := assetUploadByteHistory[userID]
	kept := samples[:0]
	for _, s := range samples {
		if s.at.After(cutoff) {
			kept = append(kept, s)
		}
	}
	kept = append(kept, uploadByteSample{at: now, bytes: n})
	assetUploadByteHistory[userID] = kept
}

func checkAssetUploadEligibility(userID int) (int, string, string, bool) {
	if userID <= 0 || model.DB == nil {
		return 0, "", "", true
	}
	user, err := model.GetUserCache(userID)
	if err != nil || user == nil || user.Status != common.UserStatusEnabled {
		return http.StatusForbidden, "account_disabled", "Account is not eligible to upload assets", false
	}
	if user.Quota > 0 {
		return 0, "", "", true
	}
	hasSub, subErr := model.HasActiveUserSubscription(userID)
	if subErr == nil && hasSub {
		return 0, "", "", true
	}
	return http.StatusForbidden, "insufficient_quota", "A positive balance or active subscription is required to upload reference assets", false
}

// Canvas assets are the reference images, videos and audio files the canvas uploads
// before a generation request. They go to public object storage because some upstream
// video models only accept URLs instead of inline payloads.
const (
	// canvasAssetField is the multipart field the canvas posts the file in.
	canvasAssetField = "file"
	// canvasAssetFormSlack is the extra room allowed for multipart headers and boundaries
	// on top of the configured object size limit.
	canvasAssetFormSlack = 1 << 20
	// canvasAssetSniffBytes is how much of the file is read to detect its type.
	canvasAssetSniffBytes = 4096
)

// canvasAssetExtensions maps an accepted MIME type to the extension used for the object
// key when the uploaded filename has none.
var canvasAssetExtensions = map[string]string{
	"image/png":       ".png",
	"image/jpeg":      ".jpg",
	"image/jpg":       ".jpg",
	"image/webp":      ".webp",
	"image/gif":       ".gif",
	"video/mp4":       ".mp4",
	"video/x-m4v":     ".mp4",
	"video/quicktime": ".mov",
	"video/webm":      ".webm",
	"audio/mpeg":      ".mp3",
	"audio/mp3":       ".mp3",
	"audio/wav":       ".wav",
	"audio/wave":      ".wav",
	"audio/x-wav":     ".wav",
	"audio/mp4":       ".m4a",
	"audio/x-m4a":     ".m4a",
	"audio/aac":       ".m4a",
}

// isoBMFFImageBrands lists still-image / image-sequence ftyp major brands that must never
// be misclassified as MP4 video even when they include generic compatible brands like `isom`.
var isoBMFFImageBrands = map[string]bool{
	"avif": true,
	"avis": true,
	"heic": true,
	"heix": true,
	"hevc": true,
	"hevx": true,
	"mif1": true,
	"msf1": true,
	"heim": true,
	"heis": true,
	"hevm": true,
	"hevs": true,
	"avic": true,
	"avcs": true,
	"jp2 ": true,
	"jpx ": true,
	"jpm ": true,
}

// isoBMFFVideoBrands lists MP4 / ISO BMFF video brands, including modern HEVC / AV1 / CMAF
// brands missing from mimetype v1.4.3's static major-brand table.
var isoBMFFVideoBrands = map[string]bool{
	"isom": true,
	"iso2": true,
	"iso3": true,
	"iso4": true,
	"iso5": true,
	"iso6": true,
	"iso7": true,
	"iso8": true,
	"iso9": true,
	"mp41": true,
	"mp42": true,
	"mp4v": true,
	"mp71": true,
	"mmp4": true,
	"avc1": true,
	"hvc1": true,
	"hev1": true,
	"av01": true,
	"dash": true,
	"cmfc": true,
	"cmfs": true,
	"dby1": true,
	"db4h": true,
	"M4V ": true,
	"M4VH": true,
	"M4VP": true,
	"XAVC": true,
	"F4V ": true,
	"F4P ": true,
}

// isoBMFFAudioBrands lists MP4 audio-only ftyp brands.
var isoBMFFAudioBrands = map[string]bool{
	"M4A ": true,
	"M4B ": true,
	"M4P ": true,
	"F4A ": true,
	"F4B ": true,
}

// canvasAssetResponse is the payload the canvas receives.
type canvasAssetResponse struct {
	URL  string `json:"url"`
	Key  string `json:"key"`
	Size int64  `json:"size"`
	Mime string `json:"mime"`
}

// UploadCanvasAsset stores one reference asset and returns its public URL.
//
// The route sits behind token authentication, so the caller is a canvas workspace holding
// an `sk-` key rather than a console session.
func UploadCanvasAsset(c *gin.Context) {
	if !common.CanvasAssetStorageEnabled() {
		abortCanvasAsset(c, http.StatusServiceUnavailable, "storage_disabled", "Asset storage is not configured on this server")
		return
	}

	uploadReferenceAsset(c, false)
}

// UploadStudioAsset stores one temporary video reference in the dedicated COS namespace.
func UploadStudioAsset(c *gin.Context) {
	if !common.StudioAssetStorageEnabled() {
		abortCanvasAsset(c, http.StatusServiceUnavailable, "storage_disabled", "Asset storage is not configured on this server")
		return
	}
	uploadReferenceAsset(c, true)
}

func uploadReferenceAsset(c *gin.Context, studio bool) {
	scope := "canvas"
	if studio {
		scope = "studio"
	}
	userID := c.GetInt("id")
	tokenID := c.GetInt("token_id")

	if status, code, msg, ok := checkAssetUploadEligibility(userID); !ok {
		common.SysLog(common.LogText("%s asset rejected (%d): user=%d token=%d code=%s", scope, status, userID, tokenID, code))
		abortCanvasAsset(c, status, code, msg)
		return
	}
	hourlyCap := common.AssetUploadMaxBytesPerHour()
	if userID > 0 && hourlyCap > 0 && userHourlyUploadBytes(userID, time.Now()) >= hourlyCap {
		common.SysLog(common.LogText("%s asset rejected (429): user=%d token=%d code=upload_quota_exceeded", scope, userID, tokenID))
		abortCanvasAsset(c, http.StatusTooManyRequests, "upload_quota_exceeded", "Hourly reference asset upload quota exceeded. Please try again later.")
		return
	}

	maxBytes := common.COSMaxUploadBytes()
	// Bound the raw multipart request stream so an abusive payload cannot keep streaming
	// past the configured asset size limit plus multipart framing overhead.
	bodyLimit := min(maxBytes, math.MaxInt64-canvasAssetFormSlack) + canvasAssetFormSlack
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, bodyLimit)

	// Stream the multipart request rather than calling FormFile/ParseMultipartForm so:
	// 1. Non-media or markup payloads are rejected after reading only the leading 4KB.
	// 2. Local storage writes directly to disk with constant memory instead of buffering
	//    the entire file twice in RAM.
	multipartReader, err := c.Request.MultipartReader()
	if err != nil {
		if isUploadTooLargeError(err) {
			common.SysLog(common.LogText("%s asset rejected (413): user=%d token=%d err=%s", scope, userID, tokenID, err.Error()))
			abortCanvasAsset(c, http.StatusRequestEntityTooLarge, "payload_too_large", fmt.Sprintf("File is larger than %d bytes", maxBytes))
			return
		}
		common.SysLog(common.LogText("%s asset rejected (400): user=%d token=%d err=invalid multipart: %s", scope, userID, tokenID, err.Error()))
		abortCanvasAsset(c, http.StatusBadRequest, "invalid_request", "A multipart field named `file` is required")
		return
	}

	var filePart io.ReadCloser
	var partFilename string
	var declaredContentType string
	for {
		part, partErr := multipartReader.NextPart()
		if errors.Is(partErr, io.EOF) {
			break
		}
		if partErr != nil {
			if isUploadTooLargeError(partErr) {
				common.SysLog(common.LogText("%s asset rejected (413): user=%d token=%d err=%s", scope, userID, tokenID, partErr.Error()))
				abortCanvasAsset(c, http.StatusRequestEntityTooLarge, "payload_too_large", fmt.Sprintf("File is larger than %d bytes", maxBytes))
				return
			}
			common.SysLog(common.LogText("%s asset rejected (400): user=%d token=%d err=read multipart: %s", scope, userID, tokenID, partErr.Error()))
			abortCanvasAsset(c, http.StatusBadRequest, "invalid_request", "A multipart field named `file` is required")
			return
		}
		if part.FormName() == canvasAssetField {
			filePart = part
			partFilename = part.FileName()
			declaredContentType = part.Header.Get("Content-Type")
			break
		}
		_ = part.Close()
	}
	if filePart == nil {
		common.SysLog(common.LogText("%s asset rejected (400): user=%d token=%d err=missing file field", scope, userID, tokenID))
		abortCanvasAsset(c, http.StatusBadRequest, "invalid_request", "A multipart field named `file` is required")
		return
	}
	defer func() {
		_ = filePart.Close()
	}()

	// Read only the leading sniff window first (capped at maxBytes+1 when maxBytes is smaller
	// than the sniff window so oversized small-limit uploads still return 413 cleanly).
	sniffCap := int64(canvasAssetSniffBytes)
	if maxBytes < sniffCap {
		sniffCap = maxBytes + 1
	}
	probeBuf := make([]byte, sniffCap)
	probeLen, readErr := io.ReadFull(filePart, probeBuf)
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		if isUploadTooLargeError(readErr) {
			common.SysLog(common.LogText("%s asset rejected (413): user=%d token=%d file=%q err=%s", scope, userID, tokenID, partFilename, readErr.Error()))
			abortCanvasAsset(c, http.StatusRequestEntityTooLarge, "payload_too_large", fmt.Sprintf("File is larger than %d bytes", maxBytes))
			return
		}
		common.SysLog(common.LogText("%s asset rejected (400): user=%d token=%d file=%q err=read probe: %s", scope, userID, tokenID, partFilename, readErr.Error()))
		abortCanvasAsset(c, http.StatusBadRequest, "invalid_request", "The uploaded file could not be read")
		return
	}
	if probeLen == 0 {
		common.SysLog(common.LogText("%s asset rejected (400): user=%d token=%d file=%q err=empty file", scope, userID, tokenID, partFilename))
		abortCanvasAsset(c, http.StatusBadRequest, "empty_file", "The uploaded file is empty")
		return
	}
	if int64(probeLen) > maxBytes {
		common.SysLog(common.LogText("%s asset rejected (413): user=%d token=%d file=%q max=%d", scope, userID, tokenID, partFilename, maxBytes))
		abortCanvasAsset(c, http.StatusRequestEntityTooLarge, "payload_too_large", fmt.Sprintf("File is larger than %d bytes", maxBytes))
		return
	}

	probe := probeBuf[:probeLen]
	mimeType, ext, err := resolveReferenceAssetType(probe, declaredContentType, studio)
	if err != nil {
		common.SysLog(common.LogText("%s asset rejected (415): user=%d token=%d file=%q declared=%q err=%s",
			scope, userID, tokenID, partFilename, declaredContentType, err.Error()))
		abortCanvasAsset(c, http.StatusUnsupportedMediaType, "unsupported_media_type", err.Error())
		return
	}
	if normDeclared := normalizeMimeType(declaredContentType); normDeclared != "" &&
		!isGenericBinaryMime(normDeclared) && normDeclared != mimeType {
		common.SysLog(common.LogText("%s asset mime normalized: user=%d token=%d file=%q declared=%q resolved=%q ext=%s",
			scope, userID, tokenID, partFilename, normDeclared, mimeType, ext))
	}

	var payloadStream io.Reader
	if errors.Is(readErr, io.EOF) || errors.Is(readErr, io.ErrUnexpectedEOF) {
		payloadStream = bytes.NewReader(probe)
	} else {
		payloadStream = io.MultiReader(bytes.NewReader(probe), filePart)
	}

	// Both local and COS backends derive the public URL from CANVAS_ASSET_BASE_URL or the
	// incoming request's forwarded host when unconfigured.
	ctx := common.WithCanvasAssetBaseURL(c.Request.Context(), common.CanvasAssetBaseFromRequest(c.Request))

	var (
		key       string
		publicURL string
		written   int64
	)
	if studio {
		key, publicURL, written, err = common.StoreStudioAssetReader(ctx, ext, payloadStream, maxBytes, mimeType)
	} else {
		key, err = common.CanvasAssetKey(ext)
		if err != nil {
			common.SysError(common.LogText("failed to build canvas asset key: %s", err.Error()))
			abortCanvasAsset(c, http.StatusInternalServerError, "storage_key_failed", "The asset could not be stored")
			return
		}
		publicURL, written, err = common.StoreCanvasAssetReader(ctx, key, payloadStream, maxBytes, mimeType)
	}
	if err != nil {
		if isUploadTooLargeError(err) {
			common.SysLog(common.LogText("%s asset rejected (413): user=%d token=%d file=%q max=%d", scope, userID, tokenID, partFilename, maxBytes))
			abortCanvasAsset(c, http.StatusRequestEntityTooLarge, "payload_too_large", fmt.Sprintf("File is larger than %d bytes", maxBytes))
			return
		}
		if errors.Is(err, common.ErrCanvasAssetDiskFull) {
			common.SysError(common.LogText("%s asset rejected (507): local storage disk cap reached user=%d", scope, userID))
			abortCanvasAsset(c, http.StatusInsufficientStorage, "storage_quota_exceeded", "Temporary asset storage is full, please try again later")
			return
		}
		if errors.Is(err, common.ErrCanvasAssetEmpty) {
			abortCanvasAsset(c, http.StatusBadRequest, "empty_file", "The uploaded file is empty")
			return
		}
		if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, context.Canceled) {
			common.SysLog(common.LogText("%s asset interrupted (400): user=%d token=%d file=%q err=%s", scope, userID, tokenID, partFilename, err.Error()))
			abortCanvasAsset(c, http.StatusBadRequest, "invalid_request", "The uploaded file could not be read")
			return
		}
		common.SysError(common.LogText("failed to upload %s asset %s (user=%d): %s", scope, key, userID, err.Error()))
		abortCanvasAsset(c, http.StatusBadGateway, "storage_upload_failed", "The asset could not be uploaded")
		return
	}

	recordUserUploadBytes(userID, written, time.Now())
	// No credentials in the log line: the key alone is enough to find the object.
	common.SysLog(common.LogText("%s asset uploaded: key=%s size=%d mime=%s token=%d user=%d",
		scope, key, written, mimeType, tokenID, userID))

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": canvasAssetResponse{
			URL:  publicURL,
			Key:  key,
			Size: written,
			Mime: mimeType,
		},
	})
}

func isUploadTooLargeError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, common.ErrCanvasAssetTooLarge) {
		return true
	}
	var tooLarge *http.MaxBytesError
	return errors.As(err, &tooLarge) || strings.Contains(err.Error(), "request body too large")
}

// abortCanvasAsset answers with the OpenAI error envelope the rest of `/v1` uses.
func abortCanvasAsset(c *gin.Context, status int, code string, message string) {
	c.AbortWithStatusJSON(status, gin.H{
		"error": types.OpenAIError{
			Message: message,
			Type:    "new_api_error",
			Code:    code,
		},
	})
}

// resolveReferenceAssetType decides what an upload really is from its bytes.
//
// The bytes are always authoritative: markup (SVG/HTML/XML) and non-media payloads are
// refused regardless of the declared Content-Type, and the stored extension and served MIME
// type always come from the detected bytes rather than the client's filename or header.
//
// When the bytes are a valid accepted media format, benign same-family or container-level
// declaration mismatches (e.g. a PNG saved with a .jpg extension declared as image/jpeg, or
// an MP4 declared as video/quicktime or application/mp4) are accepted and normalized to the
// sniffed type instead of failing with 415.
func resolveReferenceAssetType(probe []byte, declared string, studio bool) (string, string, error) {
	if len(probe) > canvasAssetSniffBytes {
		probe = probe[:canvasAssetSniffBytes]
	}
	sniffed := normalizeMimeType(mimetype.Detect(probe).String())
	if sniffed == "image/vnd.mozilla.apng" {
		sniffed = "image/png"
	}
	// mimetype v1.4.3 only checks a static list of ftyp major brands (missing hvc1/hev1/av01/
	// iso7-9/cmfc/dby1/XAVC) and checks QuickTime leading atoms (free/wide/skip) before ftyp.
	// Inspect the ISO BMFF ftyp box directly when sniffing fails or provisionally hits QuickTime.
	if canvasAssetExtensions[sniffed] == "" || sniffed == "video/quicktime" {
		if isoMime := detectISOBMFFMedia(probe); isoMime != "" {
			sniffed = isoMime
		}
	}
	if canvasAssetMarkupLike(sniffed) {
		return "", "", errors.New("Unsupported content type: " + sniffed)
	}
	ext := canvasAssetExtensions[sniffed]
	if ext == "" || (studio && sniffed == "audio/aac") {
		return "", "", errors.New("Unsupported content type: " + sniffed + "; accepted types: " + strings.Join(common.CanvasAssetExtensions, " "))
	}
	sniffed = canonicalCanvasAssetMime(sniffed)

	declared = normalizeMimeType(declared)
	if declared != "" && !isGenericBinaryMime(declared) {
		if canvasAssetMarkupLike(declared) || !canvasAssetDeclaredCompatible(declared, sniffed) {
			return "", "", errors.New("Unsupported content type: " + declared)
		}
	}
	return sniffed, ext, nil
}

// canonicalCanvasAssetMime maps synonym sniffed types to the canonical MIME served by
// canvasAssetContentType.
func canonicalCanvasAssetMime(mimeType string) string {
	switch mimeType {
	case "image/jpg":
		return "image/jpeg"
	case "video/x-m4v":
		return "video/mp4"
	case "audio/x-m4a":
		return "audio/mp4"
	case "audio/mp3":
		return "audio/mpeg"
	case "audio/wave", "audio/x-wav":
		return "audio/wav"
	default:
		return mimeType
	}
}

// isGenericBinaryMime reports whether declared is a fallback binary MIME that browsers or
// uploaders emit when they have no specific type information.
func isGenericBinaryMime(mimeType string) bool {
	return mimeType == "application/octet-stream" || mimeType == "binary/octet-stream"
}

// canvasAssetDeclaredCompatible reports whether a non-empty, non-generic declared MIME is
// compatible with the authoritative sniffed media family.
//
// Within the image family, browsers and OS registries frequently mislabel real PNG/WebP/JPEG
// bytes based on filename extensions (e.g. a PNG renamed to .jpg -> image/jpeg). Within
// audio/video containers, ISO BMFF and WebM files routinely cross between video/*, audio/*,
// and application/mp4. Cross-family mismatches (e.g. image bytes declared as video/mp4) and
// non-media declarations are still rejected.
func canvasAssetDeclaredCompatible(declared string, sniffed string) bool {
	if canvasAssetMarkupLike(declared) {
		return false
	}
	if strings.HasPrefix(sniffed, "image/") {
		return strings.HasPrefix(declared, "image/")
	}
	if strings.HasPrefix(sniffed, "video/") || strings.HasPrefix(sniffed, "audio/") {
		return strings.HasPrefix(declared, "video/") ||
			strings.HasPrefix(declared, "audio/") ||
			declared == "application/mp4"
	}
	return false
}

// detectISOBMFFMedia scans leading top-level ISO BMFF boxes in probe for an `ftyp` box and
// classifies MP4 video, QuickTime MOV, and M4A audio by inspecting both the major brand and
// compatible brands. Still-image ISO BMFF formats (HEIC/AVIF/JP2) are explicitly excluded.
func detectISOBMFFMedia(probe []byte) string {
	const maxTopLevelBoxes = 16
	offset := 0
	for i := 0; i < maxTopLevelBoxes && offset+8 <= len(probe); i++ {
		boxSize := uint64(binary.BigEndian.Uint32(probe[offset : offset+4]))
		boxType := probe[offset+4 : offset+8]
		if !isPrintableBoxType(boxType) {
			return ""
		}
		headerLen := uint64(8)
		if boxSize == 1 {
			if offset+16 > len(probe) {
				return ""
			}
			boxSize = binary.BigEndian.Uint64(probe[offset+8 : offset+16])
			headerLen = 16
		}
		if string(boxType) == "ftyp" {
			if boxSize < headerLen+4 {
				return ""
			}
			brandStart := offset + int(headerLen)
			if brandStart+4 > len(probe) {
				return ""
			}
			boxEnd := len(probe)
			if boxSize > 0 && uint64(offset)+boxSize < uint64(boxEnd) {
				boxEnd = offset + int(boxSize)
			}
			return classifyFTYPBox(probe[brandStart:boxEnd])
		}
		// Only walk past valid container padding/wrapper atoms when searching for a non-leading ftyp.
		if !isSkippableISOBMFFBox(string(boxType)) {
			return ""
		}
		if boxSize < headerLen || uint64(offset)+boxSize > uint64(len(probe)) {
			return ""
		}
		offset += int(boxSize)
	}
	return ""
}

func classifyFTYPBox(ftypPayload []byte) string {
	if len(ftypPayload) < 4 {
		return ""
	}
	major := string(ftypPayload[:4])
	if isoBMFFImageBrands[major] {
		return ""
	}
	if isoBMFFAudioBrands[major] {
		return "audio/mp4"
	}
	if major == "qt  " {
		return "video/quicktime"
	}
	if isoBMFFVideoBrands[major] {
		return "video/mp4"
	}
	// Bytes 4..8 are minor_version; compatible brands start at offset 8 in 4-byte increments.
	hasQuickTime := false
	hasAudio := false
	for pos := 8; pos+4 <= len(ftypPayload); pos += 4 {
		brand := string(ftypPayload[pos : pos+4])
		if isoBMFFVideoBrands[brand] {
			return "video/mp4"
		}
		if brand == "qt  " {
			hasQuickTime = true
		}
		if isoBMFFAudioBrands[brand] {
			hasAudio = true
		}
	}
	if hasQuickTime {
		return "video/quicktime"
	}
	if hasAudio {
		return "audio/mp4"
	}
	return ""
}

func isPrintableBoxType(b []byte) bool {
	for _, c := range b {
		if c < 0x20 || c > 0x7e {
			return false
		}
	}
	return true
}

func isSkippableISOBMFFBox(boxType string) bool {
	switch boxType {
	case "free", "skip", "wide", "pnot", "junk", "uuid":
		return true
	default:
		return false
	}
}

// normalizeMimeType lowercases a content type and drops its parameters.
func normalizeMimeType(value string) string {
	if index := strings.Index(value, ";"); index >= 0 {
		value = value[:index]
	}
	return strings.ToLower(strings.TrimSpace(value))
}

// canvasAssetMarkupLike reports whether a sniffed type is markup (HTML/SVG/XML), which is
// never a valid canvas asset even when the declared type claims otherwise.
func canvasAssetMarkupLike(mimeType string) bool {
	lower := strings.ToLower(mimeType)
	return strings.Contains(lower, "html") || strings.Contains(lower, "xml") || strings.Contains(lower, "svg")
}

// canvasAssetMimeAllowed keeps the accepted families and always refuses SVG, HTML and XML.
func canvasAssetMimeAllowed(mimeType string) bool {
	lower := normalizeMimeType(mimeType)
	if lower == "" || canvasAssetMarkupLike(lower) {
		return false
	}
	return strings.HasPrefix(lower, "image/") || strings.HasPrefix(lower, "video/") || strings.HasPrefix(lower, "audio/")
}

// ServeCanvasAsset serves a locally stored reference asset.
//
// The route is public on purpose: the URL is handed to an upstream video provider, which
// fetches it without any credential. The key shape is validated before the filesystem is
// touched, and an invalid or missing key answers 404 like any unknown path, so the
// directory layout is never disclosed.
func ServeCanvasAsset(c *gin.Context) {
	key := strings.TrimPrefix(c.Param("key"), "/")
	if common.CanvasAssetStorage() != common.CanvasAssetStorageLocal || !common.IsCanvasAssetKey(key) {
		c.Status(http.StatusNotFound)
		return
	}
	file, err := common.OpenCanvasAsset(key)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	defer func() {
		_ = file.Close()
	}()
	info, err := file.Stat()
	if err != nil || info.IsDir() {
		c.Status(http.StatusNotFound)
		return
	}

	header := c.Writer.Header()
	header.Set("Content-Type", canvasAssetContentType(key))
	header.Set("X-Content-Type-Options", "nosniff")
	// Align cache max-age with the asset's server-side TTL so expired assets are not
	// retained indefinitely by upstream proxies/CDNs after cleanup.
	ttlSeconds := int(common.CanvasAssetTTL().Seconds())
	if ttlSeconds <= 0 {
		ttlSeconds = 3600
	}
	header.Set("Cache-Control", fmt.Sprintf("public, max-age=%d", ttlSeconds))
	// http.ServeContent adds Range/If-* handling, which is what makes video seeking work.
	http.ServeContent(c.Writer, c.Request, info.Name(), info.ModTime(), file)
}

// canvasAssetContentType resolves the content type from the key extension.
func canvasAssetContentType(key string) string {
	switch strings.ToLower(filepath.Ext(key)) {
	case ".png":
		return "image/png"
	case ".jpg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".mp4":
		return "video/mp4"
	case ".mov":
		return "video/quicktime"
	case ".webm":
		return "video/webm"
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	case ".m4a":
		return "audio/mp4"
	default:
		return "application/octet-stream"
	}
}
