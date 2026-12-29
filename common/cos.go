package common

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Canvas reference assets (images/videos/audio the canvas sends with a request) are
// uploaded to a public-read, private-write object storage bucket and referenced by URL,
// because some upstream video models only accept URLs instead of inline payloads.
//
// The implementation is deliberately dependency-free: only `PUT Object` is needed, so a
// hand-rolled v5 signature is smaller than pulling in the full vendor SDK. Every value
// comes from the environment; when the pair of credentials is missing the feature
// reports itself as disabled and the routes answer 503 instead of failing at request
// time.

const (
	// EnvCOSSecretID is the sub-account SecretId allowed to write the bucket.
	EnvCOSSecretID = "COS_SECRET_ID"
	// EnvCOSSecretKey is the sub-account SecretKey.
	EnvCOSSecretKey = "COS_SECRET_KEY"
	// EnvCOSBucket is the bucket name including the app id, e.g. `name-1250000000`.
	EnvCOSBucket = "COS_BUCKET"
	// EnvCOSRegion is the bucket region, e.g. `ap-guangzhou`.
	EnvCOSRegion = "COS_REGION"
	// EnvCOSPublicBase overrides the public URL prefix of the bucket.
	EnvCOSPublicBase = "COS_PUBLIC_BASE"
	// EnvCOSUploadPrefix is the key prefix every canvas object is stored under.
	EnvCOSUploadPrefix = "COS_UPLOAD_PREFIX"
	// EnvStudioCOSUploadPrefix selects the dedicated COS prefix for studio assets.
	EnvStudioCOSUploadPrefix = "STUDIO_COS_UPLOAD_PREFIX"
	// EnvCOSMaxBytes caps a single upload.
	EnvCOSMaxBytes = "COS_MAX_BYTES"
	// EnvCOSAssetTTLHours is how long an uploaded canvas asset is kept.
	EnvCOSAssetTTLHours = "COS_ASSET_TTL_HOURS"
	// EnvCOSCleanupIntervalMinutes is how often the cleanup sweep runs.
	EnvCOSCleanupIntervalMinutes = "COS_CLEANUP_INTERVAL_MINUTES"
)

// Default values used when the corresponding environment variable is unset.
const (
	defaultCOSUploadPrefix = "canvas"
	defaultCOSMaxBytes     = int64(50 * 1024 * 1024)
	// cosSignatureTTL is how long a signed request stays valid.
	cosSignatureTTL = 15 * time.Minute
	// cosUploadTimeout bounds one storage request (upload, list or delete).
	cosUploadTimeout = 60 * time.Second
	// defaultCOSAssetTTL keeps a canvas asset for five hours by default.
	defaultCOSAssetTTL = 5 * time.Hour
	// defaultCOSCleanupInterval sweeps once an hour by default.
	defaultCOSCleanupInterval = 60 * time.Minute
)

// cosSetting is the resolved storage configuration for one call.
type cosSetting struct {
	secretID   string
	secretKey  string
	bucket     string
	region     string
	publicBase string
	prefix     string
	maxBytes   int64
}

// configured reports whether every value a signed request needs is present.
func (s cosSetting) configured() bool {
	return s.secretID != "" && s.secretKey != "" && s.bucket != "" && s.region != ""
}

// host is the virtual-hosted-style endpoint requests are signed for.
func (s cosSetting) host() string {
	return fmt.Sprintf("%s.cos.%s.myqcloud.com", s.bucket, s.region)
}

// publicURLForPrefix is the base URL a stored object is reachable at.
func (s cosSetting) publicURLForPrefix() string {
	if s.publicBase != "" {
		return strings.TrimRight(s.publicBase, "/")
	}
	return "https://" + s.host()
}

// loadCOSSetting reads the storage configuration from the environment.
func loadCOSSetting() cosSetting {
	prefix := strings.Trim(strings.TrimSpace(os.Getenv(EnvCOSUploadPrefix)), "/")
	if prefix == "" {
		prefix = defaultCOSUploadPrefix
	}
	maxBytes := defaultCOSMaxBytes
	if raw := strings.TrimSpace(os.Getenv(EnvCOSMaxBytes)); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil && parsed > 0 {
			maxBytes = parsed
		} else {
			SysError(LogText("failed to parse %s: %s, using default value: %d", EnvCOSMaxBytes, raw, defaultCOSMaxBytes))
		}
	}
	return cosSetting{
		secretID:   strings.TrimSpace(os.Getenv(EnvCOSSecretID)),
		secretKey:  strings.TrimSpace(os.Getenv(EnvCOSSecretKey)),
		bucket:     strings.TrimSpace(os.Getenv(EnvCOSBucket)),
		region:     strings.TrimSpace(os.Getenv(EnvCOSRegion)),
		publicBase: strings.TrimSpace(os.Getenv(EnvCOSPublicBase)),
		prefix:     prefix,
		maxBytes:   maxBytes,
	}
}

// COSEnabled reports whether object storage is configured. Callers must check it before
// advertising or accepting an upload.
func COSEnabled() bool {
	return loadCOSSetting().configured()
}

// COSMaxUploadBytes is the configured per-object upload limit.
func COSMaxUploadBytes() int64 {
	return loadCOSSetting().maxBytes
}

// COSUploadPrefix is the key prefix canvas assets are stored under.
func COSUploadPrefix() string {
	return loadCOSSetting().prefix
}

// COSPublicURL joins a stored object key with the public base URL of the bucket.
func COSPublicURL(key string) string {
	setting := loadCOSSetting()
	return setting.publicURLForPrefix() + "/" + strings.TrimLeft(key, "/")
}

// COSObjectKey builds the object key for a canvas asset: `<prefix>/YYYY/MM/<32 hex><ext>`.
//
// A random name keeps uploads unguessable, and the date folders keep the bucket browsable.
func COSObjectKey(ext string) (string, error) {
	return cosObjectKey(loadCOSSetting().prefix, "", ext)
}

func cosObjectKey(prefix, namePrefix, ext string) (string, error) {
	random := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, random); err != nil {
		return "", fmt.Errorf("generate object key: %w", err)
	}
	now := time.Now()
	return fmt.Sprintf("%s/%04d/%02d/%s%s%s", prefix, now.Year(), int(now.Month()), namePrefix, hex.EncodeToString(random), ext), nil
}

// UploadCOSObject stores data under key and returns the public URL.
//
// Only `PUT Object` is implemented; the bucket is public-read, so no signed download URL
// is needed afterwards.
func UploadCOSObject(ctx context.Context, key string, data []byte, contentType string) (string, error) {
	return uploadCOSObject(ctx, loadCOSSetting(), key, data, contentType, "")
}

func uploadCOSObject(ctx context.Context, setting cosSetting, key string, data []byte, contentType, cacheControl string) (string, error) {
	if !setting.configured() {
		return "", fmt.Errorf("object storage is not configured")
	}

	path := "/" + strings.TrimLeft(key, "/")
	signer := cosSigner{secretID: setting.secretID, secretKey: setting.secretKey, host: setting.host()}
	keyTime := signer.keyTime(time.Now())

	request, err := http.NewRequestWithContext(ctx, http.MethodPut, cosEndpointBase(setting)+path, bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("build upload request: %w", err)
	}
	request.Host = setting.host()
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	if cacheControl != "" {
		request.Header.Set("Cache-Control", cacheControl)
	}
	request.Header.Set("Authorization", signer.authorization(http.MethodPut, path, nil, keyTime))
	request.ContentLength = int64(len(data))

	response, err := cosHTTPClient().Do(request)
	if err != nil {
		return "", fmt.Errorf("upload object: %w", err)
	}
	defer func() {
		_ = response.Body.Close()
	}()

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		detail, _ := io.ReadAll(io.LimitReader(response.Body, 512))
		return "", fmt.Errorf("upload object: status %d: %s", response.StatusCode, strings.TrimSpace(string(detail)))
	}
	return setting.publicURLForPrefix() + path, nil
}

// cosSigner signs one request with the COS v5 algorithm.
type cosSigner struct {
	secretID  string
	secretKey string
	host      string
}

// keyTime renders the `<start>;<end>` validity window of a signature.
func (s cosSigner) keyTime(now time.Time) string {
	start := now.Unix()
	return fmt.Sprintf("%d;%d", start, start+int64(cosSignatureTTL/time.Second))
}

// httpString is the canonical request description that is hashed into the signature.
//
// query is the already canonical (sorted, percent-encoded) query string; an empty string
// keeps the request signature identical to a request without parameters.
func (s cosSigner) httpString(method, path, query string) string {
	return fmt.Sprintf("%s\n%s\n%s\nhost=%s\n", strings.ToLower(method), path, query, cosURLEncode(s.host))
}

// stringToSign is the outer string that the signing key signs.
func (s cosSigner) stringToSign(method, path, query, keyTime string) string {
	digest := sha1.Sum([]byte(s.httpString(method, path, query)))
	return fmt.Sprintf("sha1\n%s\n%s\n", keyTime, hex.EncodeToString(digest[:]))
}

// signKey derives the one-time key: HMAC-SHA1(secretKey, keyTime).
func (s cosSigner) signKey(keyTime string) []byte {
	mac := hmac.New(sha1.New, []byte(s.secretKey))
	mac.Write([]byte(keyTime))
	return []byte(hex.EncodeToString(mac.Sum(nil)))
}

// authorization renders the `Authorization` header value.
//
// params are the query parameters of the request; they are sorted by name and listed in
// q-url-param-list, matching the canonical query inside httpString.
func (s cosSigner) authorization(method, path string, params []cosQueryParam, keyTime string) string {
	query, paramList := canonicalQuery(params)
	mac := hmac.New(sha1.New, s.signKey(keyTime))
	mac.Write([]byte(s.stringToSign(method, path, query, keyTime)))
	signature := hex.EncodeToString(mac.Sum(nil))
	return "q-sign-algorithm=sha1" +
		"&q-ak=" + s.secretID +
		"&q-sign-time=" + keyTime +
		"&q-key-time=" + keyTime +
		"&q-header-list=host" +
		"&q-url-param-list=" + paramList +
		"&q-signature=" + signature
}

// cosQueryParam is one query parameter of a signed request.
type cosQueryParam struct {
	Key   string
	Value string
}

// canonicalQuery renders query parameters the way the v5 signature expects: sorted by name,
// percent-encoded, joined with `&`, plus the matching `a;b;c` parameter list.
func canonicalQuery(params []cosQueryParam) (query string, paramList string) {
	if len(params) == 0 {
		return "", ""
	}
	sorted := make([]cosQueryParam, len(params))
	copy(sorted, params)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Key < sorted[j].Key })

	keys := make([]string, 0, len(sorted))
	pairs := make([]string, 0, len(sorted))
	for _, param := range sorted {
		keys = append(keys, param.Key)
		pairs = append(pairs, param.Key+"="+cosURLEncode(param.Value))
	}
	return strings.Join(pairs, "&"), strings.Join(keys, ";")
}

// cosURLEncode percent-encodes the host the way the signature expects.
func cosURLEncode(value string) string {
	return strings.ReplaceAll(url.QueryEscape(value), "+", "%20")
}

// cosListMaxKeys is the largest page a bucket listing may return.
const cosListMaxKeys = 1000

// cosListMaxBody bounds how much of a listing response is read.
const cosListMaxBody = 8 << 20

// cosEndpointBase is the scheme://host requests are sent to. Tests replace it to talk to a
// local server; the signed host always stays the configured bucket host.
var cosEndpointBase = func(setting cosSetting) string {
	return "https://" + setting.host()
}

// COSObjectEntry is one object of a bucket listing.
type COSObjectEntry struct {
	Key          string
	LastModified time.Time
	Size         int64
}

// COSListResult is one page of a bucket listing.
type COSListResult struct {
	Objects     []COSObjectEntry
	IsTruncated bool
	// NextMarker continues the listing; it falls back to the last key when the service
	// omits it (it is optional without a delimiter).
	NextMarker string
}

// cosListBucketResult is the XML payload of `GET Bucket`.
type cosListBucketResult struct {
	IsTruncated string `xml:"IsTruncated"`
	NextMarker  string `xml:"NextMarker"`
	Contents    []struct {
		Key          string `xml:"Key"`
		LastModified string `xml:"LastModified"`
		Size         int64  `xml:"Size"`
	} `xml:"Contents"`
}

// cosListParams builds the canonical query of a listing request. The order matters: the
// signature lists the parameters alphabetically (marker, max-keys, prefix).
func cosListParams(prefix, marker string, maxKeys int) []cosQueryParam {
	return []cosQueryParam{
		{Key: "marker", Value: marker},
		{Key: "max-keys", Value: strconv.Itoa(maxKeys)},
		{Key: "prefix", Value: prefix},
	}
}

// COSListObjects lists up to maxKeys objects under prefix, starting after marker.
//
// Canvas assets live under a date-shaped prefix, so a plain prefix listing is enough and
// the cleanup sweep never has to walk the whole bucket.
func COSListObjects(ctx context.Context, prefix, marker string, maxKeys int) (COSListResult, error) {
	setting := loadCOSSetting()
	if !setting.configured() {
		return COSListResult{}, fmt.Errorf("object storage is not configured")
	}
	if maxKeys <= 0 || maxKeys > cosListMaxKeys {
		maxKeys = cosListMaxKeys
	}

	params := cosListParams(prefix, marker, maxKeys)
	query, _ := canonicalQuery(params)
	signer := cosSigner{secretID: setting.secretID, secretKey: setting.secretKey, host: setting.host()}
	keyTime := signer.keyTime(time.Now())

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, cosEndpointBase(setting)+"/?"+query, nil)
	if err != nil {
		return COSListResult{}, fmt.Errorf("build list request: %w", err)
	}
	request.Host = setting.host()
	request.Header.Set("Authorization", signer.authorization(http.MethodGet, "/", params, keyTime))

	response, err := cosHTTPClient().Do(request)
	if err != nil {
		return COSListResult{}, fmt.Errorf("list objects: %w", err)
	}
	defer func() {
		_ = response.Body.Close()
	}()

	body, err := io.ReadAll(io.LimitReader(response.Body, cosListMaxBody))
	if err != nil {
		return COSListResult{}, fmt.Errorf("read list response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return COSListResult{}, fmt.Errorf("list objects: status %d: %s", response.StatusCode, strings.TrimSpace(string(body)))
	}

	var payload cosListBucketResult
	if err := xml.Unmarshal(body, &payload); err != nil {
		return COSListResult{}, fmt.Errorf("parse list response: %w", err)
	}

	result := COSListResult{IsTruncated: strings.EqualFold(payload.IsTruncated, "true")}
	for _, item := range payload.Contents {
		modified, err := time.Parse(time.RFC3339, item.LastModified)
		if err != nil {
			// A malformed timestamp must not make the object look deletable.
			continue
		}
		result.Objects = append(result.Objects, COSObjectEntry{Key: item.Key, LastModified: modified, Size: item.Size})
	}
	result.NextMarker = payload.NextMarker
	if result.NextMarker == "" && len(result.Objects) > 0 {
		result.NextMarker = result.Objects[len(result.Objects)-1].Key
	}
	return result, nil
}

// COSDeleteObject removes one object. A missing object counts as success, so a repeated
// sweep stays quiet.
func COSDeleteObject(ctx context.Context, key string) error {
	setting := loadCOSSetting()
	if !setting.configured() {
		return fmt.Errorf("object storage is not configured")
	}

	path := "/" + strings.TrimLeft(key, "/")
	signer := cosSigner{secretID: setting.secretID, secretKey: setting.secretKey, host: setting.host()}
	keyTime := signer.keyTime(time.Now())

	request, err := http.NewRequestWithContext(ctx, http.MethodDelete, cosEndpointBase(setting)+path, nil)
	if err != nil {
		return fmt.Errorf("build delete request: %w", err)
	}
	request.Host = setting.host()
	request.Header.Set("Authorization", signer.authorization(http.MethodDelete, path, nil, keyTime))

	response, err := cosHTTPClient().Do(request)
	if err != nil {
		return fmt.Errorf("delete object: %w", err)
	}
	defer func() {
		_ = response.Body.Close()
	}()

	if response.StatusCode == http.StatusNotFound {
		return nil
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		detail, _ := io.ReadAll(io.LimitReader(response.Body, 512))
		return fmt.Errorf("delete object: status %d: %s", response.StatusCode, strings.TrimSpace(string(detail)))
	}
	return nil
}

// cosHTTPClient is the client used for storage requests.
func cosHTTPClient() *http.Client {
	return &http.Client{Timeout: cosUploadTimeout}
}

// cosAssetTTL is how long an uploaded canvas asset is kept before the sweep removes it.
//
// The canvas re-uploads a reference for every generation, so the assets are disposable; a
// value of zero keeps nothing and exists for testing.
func cosAssetTTL() time.Duration {
	hours, ok := cosEnvInt(EnvCOSAssetTTLHours)
	if !ok {
		return defaultCOSAssetTTL
	}
	if hours < 0 {
		return defaultCOSAssetTTL
	}
	return time.Duration(hours) * time.Hour
}

// COSCleanupInterval is how often the cleanup sweep runs.
func COSCleanupInterval() time.Duration {
	minutes, ok := cosEnvInt(EnvCOSCleanupIntervalMinutes)
	if !ok || minutes <= 0 {
		return defaultCOSCleanupInterval
	}
	return time.Duration(minutes) * time.Minute
}

// cosEnvInt reads an integer environment variable. ok is false when it is unset or invalid.
func cosEnvInt(name string) (int, bool) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return 0, false
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		SysError(LogText("failed to parse %s: %s, using the default value", name, raw))
		return 0, false
	}
	return value, true
}
