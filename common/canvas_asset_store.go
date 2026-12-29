package common

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ErrCanvasAssetTooLarge reports that a streamed reference asset exceeded the configured size cap.
var ErrCanvasAssetTooLarge = errors.New("canvas asset exceeds maximum size")

// ErrCanvasAssetEmpty reports that a streamed reference asset contained zero bytes.
var ErrCanvasAssetEmpty = errors.New("canvas asset is empty")

// ErrCanvasAssetDiskFull reports that local asset storage has reached its configured total disk cap.
var ErrCanvasAssetDiskFull = errors.New("canvas asset disk quota exceeded")

// Canvas reference assets live outside the binary: the canvas uploads a fresh copy of every
// reference before a generation request, so the bytes are short-lived and must be reachable
// by URL for the upstream video models.
//
// Two backends implement the same three primitives (store, delete, sweep):
//
//   - `local` writes the file under CANVAS_ASSET_DIR and serves it back through the public
//     `/canvas-assets/*key` route. This is the default, so an instance without a cloud
//     account still works.
//   - `cos` keeps uploading to the configured object-storage bucket.
//
// Only the storage choice changes; the key shape, the TTL sweep and the upload handler are
// shared.

// Storage backend names.
const (
	CanvasAssetStorageLocal = "local"
	CanvasAssetStorageCOS   = "cos"
)

const (
	// EnvCanvasAssetStorage selects the backend: `local` (default) or `cos`.
	EnvCanvasAssetStorage = "CANVAS_ASSET_STORAGE"
	// EnvCanvasAssetDir is the directory local storage writes into.
	EnvCanvasAssetDir = "CANVAS_ASSET_DIR"
	// EnvCanvasAssetBaseURL is the public prefix the directory is served under, for example
	// `https://cdn.example.com`. When empty the upload request's own host is used.
	EnvCanvasAssetBaseURL = "CANVAS_ASSET_BASE_URL"
	// EnvCanvasAssetMaxDiskBytes bounds total local disk bytes under CANVAS_ASSET_DIR.
	EnvCanvasAssetMaxDiskBytes = "CANVAS_ASSET_MAX_DISK_BYTES"
	// EnvAssetUploadMaxBytesPerHour bounds total bytes one user may upload per rolling hour.
	EnvAssetUploadMaxBytesPerHour = "ASSET_UPLOAD_MAX_BYTES_PER_HOUR"
)

const (
	defaultCanvasAssetDir = "/data/canvas-assets"
	// defaultCanvasAssetMaxDiskBytes caps local asset disk usage at 20 GiB by default.
	defaultCanvasAssetMaxDiskBytes = int64(20) << 30
	// defaultAssetUploadMaxBytesPerHour caps a single user to 2 GiB/hour by default.
	defaultAssetUploadMaxBytesPerHour = int64(2) << 30
	// orphanCanvasTempMaxAge is how old an incomplete `.canvas-asset-*` temp file must be
	// before a sweep reaps it.
	orphanCanvasTempMaxAge = 30 * time.Minute
	// CanvasAssetURLPath is the public route prefix the local backend is served under.
	CanvasAssetURLPath = "/canvas-assets"
	// canvasAssetDirPerm keeps the directory readable by the serving process only.
	canvasAssetDirPerm fs.FileMode = 0o750
	// canvasAssetFilePerm is the mode of a stored asset: world-readable, never executable.
	canvasAssetFilePerm fs.FileMode = 0o644
)

// canvasAssetKeyPattern is the only key shape this package will store, serve or delete.
// Anything else — traversal, absolute paths, backslashes — simply does not match.
//
// Studio references share the canvas root so one file route and one sweep cover both
// surfaces; the optional leading segment is what keeps them apart on disk.
var canvasAssetKeyPattern = regexp.MustCompile(`^(?:studio/)?\d{4}/\d{2}/[0-9a-f]{32}\.(?:png|jpg|webp|gif|mp4|mov|webm|mp3|wav|m4a)$`)

// studioAssetKeySegment marks a studio reference below the shared asset root.
const studioAssetKeySegment = "studio"

// canvasAssetBaseContextKey carries the request-derived public base into StoreCanvasAsset.
type canvasAssetBaseContextKey struct{}

// CanvasAssetStorage returns the configured backend, defaulting to local. An unknown value
// falls back to local so a typo cannot silently disable uploads.
func CanvasAssetStorage() string {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(EnvCanvasAssetStorage))) {
	case CanvasAssetStorageCOS:
		return CanvasAssetStorageCOS
	default:
		return CanvasAssetStorageLocal
	}
}

// CanvasAssetDir is the absolute directory local storage writes into.
func CanvasAssetDir() string {
	if dir := strings.TrimSpace(os.Getenv(EnvCanvasAssetDir)); dir != "" {
		return dir
	}
	return defaultCanvasAssetDir
}

// CanvasAssetBaseURL is the configured public prefix, without a trailing slash.
func CanvasAssetBaseURL() string {
	return strings.TrimRight(strings.TrimSpace(os.Getenv(EnvCanvasAssetBaseURL)), "/")
}

// CanvasAssetTTL is how long an uploaded asset is kept; the sweep removes anything older.
func CanvasAssetTTL() time.Duration {
	return cosAssetTTL()
}

// CanvasAssetMaxDiskBytes returns the configured total local disk budget (bytes).
func CanvasAssetMaxDiskBytes() int64 {
	raw := strings.TrimSpace(os.Getenv(EnvCanvasAssetMaxDiskBytes))
	if raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil && parsed > 0 {
			return parsed
		}
	}
	return defaultCanvasAssetMaxDiskBytes
}

// AssetUploadMaxBytesPerHour returns the per-user rolling 1-hour upload byte quota.
func AssetUploadMaxBytesPerHour() int64 {
	raw := strings.TrimSpace(os.Getenv(EnvAssetUploadMaxBytesPerHour))
	if raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil && parsed > 0 {
			return parsed
		}
	}
	return defaultAssetUploadMaxBytesPerHour
}

var (
	canvasDiskUsageMu   sync.Mutex
	canvasDiskUsageDir  string
	canvasDiskUsageAt   time.Time
	canvasDiskUsageSize atomic.Int64
)

func canvasAssetLocalDiskBytes(root string) int64 {
	cleanRoot := filepath.Clean(root)
	canvasDiskUsageMu.Lock()
	if canvasDiskUsageDir == cleanRoot && time.Since(canvasDiskUsageAt) < 10*time.Second {
		canvasDiskUsageMu.Unlock()
		return canvasDiskUsageSize.Load()
	}
	var total int64
	_ = filepath.WalkDir(cleanRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		if info, infoErr := entry.Info(); infoErr == nil {
			total += info.Size()
		}
		return nil
	})
	canvasDiskUsageDir = cleanRoot
	canvasDiskUsageAt = time.Now()
	canvasDiskUsageSize.Store(total)
	canvasDiskUsageMu.Unlock()
	return total
}

func adjustCanvasAssetLocalDiskBytes(delta int64) {
	for {
		cur := canvasDiskUsageSize.Load()
		next := cur + delta
		if next < 0 {
			next = 0
		}
		if canvasDiskUsageSize.CompareAndSwap(cur, next) {
			return
		}
	}
}

// CanvasAssetStorageEnabled reports whether assets can be stored right now.
//
// The local backend is always usable as long as its directory can be created; the COS
// backend keeps requiring a configured bucket.
func CanvasAssetStorageEnabled() bool {
	if CanvasAssetStorage() == CanvasAssetStorageCOS {
		return COSEnabled()
	}
	return ensureCanvasAssetDir(CanvasAssetDir()) == nil
}

// ensureCanvasAssetDir creates the asset root on demand.
func ensureCanvasAssetDir(dir string) error {
	if strings.TrimSpace(dir) == "" {
		return fmt.Errorf("canvas asset directory is empty")
	}
	if err := os.MkdirAll(dir, canvasAssetDirPerm); err != nil {
		return fmt.Errorf("create canvas asset directory: %w", err)
	}
	return nil
}

// IsCanvasAssetKey reports whether key has the shape this package produces.
func IsCanvasAssetKey(key string) bool {
	return canvasAssetKeyPattern.MatchString(key)
}

// CanvasAssetKey builds a fresh object key for an extension.
//
// Local keys are `<YYYY>/<MM>/<32 hex><ext>`; the COS backend keeps its configured prefix so
// existing buckets stay readable.
func CanvasAssetKey(ext string) (string, error) {
	ext = strings.ToLower(strings.TrimSpace(ext))
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	if !CanvasAssetExtensionAllowed(ext) {
		return "", fmt.Errorf("unsupported canvas asset extension: %s", ext)
	}
	if CanvasAssetStorage() == CanvasAssetStorageCOS {
		return COSObjectKey(ext)
	}
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("generate canvas asset key: %w", err)
	}
	now := time.Now()
	return fmt.Sprintf("%04d/%02d/%s%s", now.Year(), int(now.Month()), hex.EncodeToString(random), ext), nil
}

// StudioAssetKey builds a fresh local key for a studio reference.
//
// The local backend keeps both surfaces under one root, so the key is the canvas shape
// with a leading segment that separates the two. ServeCanvasAsset and the sweep both
// accept it through canvasAssetKeyPattern.
func StudioAssetKey(ext string) (string, error) {
	ext = strings.ToLower(strings.TrimSpace(ext))
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	if !CanvasAssetExtensionAllowed(ext) {
		return "", fmt.Errorf("unsupported studio asset extension: %s", ext)
	}
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("generate studio asset key: %w", err)
	}
	now := time.Now()
	return fmt.Sprintf("%s/%04d/%02d/%s%s", studioAssetKeySegment, now.Year(), int(now.Month()), hex.EncodeToString(random), ext), nil
}

// CanvasAssetLocalPath maps a key onto the filesystem path it is stored at.
//
// The key is validated first and the joined path is checked again afterwards: a key that
// somehow reaches this function with a traversal segment must never resolve outside the
// asset root, because the sweep deletes whatever it finds there.
func CanvasAssetLocalPath(key string) (string, error) {
	if !IsCanvasAssetKey(key) {
		return "", fmt.Errorf("invalid canvas asset key: %s", key)
	}
	root := filepath.Clean(CanvasAssetDir())
	full := filepath.Clean(filepath.Join(root, filepath.FromSlash(key)))
	if !strings.HasPrefix(full, root+string(os.PathSeparator)) {
		return "", fmt.Errorf("canvas asset key escapes the asset directory: %s", key)
	}
	return full, nil
}

// WithCanvasAssetBaseURL records the public base derived from an upload request, used when
// CANVAS_ASSET_BASE_URL is not configured.
func WithCanvasAssetBaseURL(ctx context.Context, base string) context.Context {
	return context.WithValue(ctx, canvasAssetBaseContextKey{}, strings.TrimRight(strings.TrimSpace(base), "/"))
}

// canvasAssetBase resolves the public prefix for one store call.
func canvasAssetBase(ctx context.Context) string {
	if base := CanvasAssetBaseURL(); base != "" {
		return base
	}
	if ctx != nil {
		if base, ok := ctx.Value(canvasAssetBaseContextKey{}).(string); ok {
			return strings.TrimRight(base, "/")
		}
	}
	return ""
}

// CanvasAssetBaseFromRequest derives the public base of the running server from a request.
//
// A reverse proxy terminates TLS, so the forwarded headers win over the raw connection: the
// direct request would otherwise advertise an internal host or plain http.
func CanvasAssetBaseFromRequest(r *http.Request) string {
	if r == nil {
		return ""
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if proto := strings.ToLower(firstForwardedValue(r.Header.Get("X-Forwarded-Proto"))); proto == "http" || proto == "https" {
		scheme = proto
	}
	host := strings.TrimSpace(r.Host)
	if forwarded := firstForwardedValue(r.Header.Get("X-Forwarded-Host")); forwarded != "" && isSafeAssetHost(forwarded) {
		host = forwarded
	}
	if !isSafeAssetHost(host) {
		return ""
	}
	return scheme + "://" + host
}

func isSafeAssetHost(host string) bool {
	if host == "" || len(host) > 255 {
		return false
	}
	if strings.ContainsAny(host, " \t\r\n/\\@?#") {
		return false
	}
	return true
}

// firstForwardedValue picks the first entry of a comma-separated forwarded header.
func firstForwardedValue(value string) string {
	if value == "" {
		return ""
	}
	if index := strings.Index(value, ","); index >= 0 {
		value = value[:index]
	}
	return strings.TrimSpace(value)
}

// StoreCanvasAsset writes data under key and returns its public URL.
//
// The URL is absolute when a base is known (configured, or carried on the context from the
// upload request) and the relative route path otherwise.
func StoreCanvasAsset(ctx context.Context, key string, data []byte, mime string) (string, error) {
	if !IsCanvasAssetKey(key) {
		return "", fmt.Errorf("invalid canvas asset key: %s", key)
	}
	if CanvasAssetStorage() == CanvasAssetStorageCOS {
		return UploadCOSObject(ctx, key, data, mime)
	}
	if err := writeCanvasAssetLocalFile(key, data); err != nil {
		return "", err
	}
	return canvasAssetURL(ctx, key), nil
}

// StoreCanvasAssetReader streams up to maxBytes from reader under key and returns its public URL
// and written byte count. Local storage writes directly to disk via a temp file without copying
// the entire payload into heap memory.
func StoreCanvasAssetReader(ctx context.Context, key string, reader io.Reader, maxBytes int64, mime string) (string, int64, error) {
	if !IsCanvasAssetKey(key) {
		return "", 0, fmt.Errorf("invalid canvas asset key: %s", key)
	}
	if CanvasAssetStorage() == CanvasAssetStorageCOS {
		data, err := readBoundedCanvasAsset(reader, maxBytes)
		if err != nil {
			return "", 0, err
		}
		publicURL, err := UploadCOSObject(ctx, key, data, mime)
		if err != nil {
			return "", 0, err
		}
		return publicURL, int64(len(data)), nil
	}
	written, err := writeCanvasAssetLocalReader(key, reader, maxBytes)
	if err != nil {
		return "", 0, err
	}
	return canvasAssetURL(ctx, key), written, nil
}

// readBoundedCanvasAsset reads at most maxBytes from reader into memory (used by the COS backend).
func readBoundedCanvasAsset(reader io.Reader, maxBytes int64) ([]byte, error) {
	limit := maxBytes
	if limit <= 0 {
		limit = COSMaxUploadBytes()
	}
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, ErrCanvasAssetEmpty
	}
	if int64(len(data)) > limit {
		return nil, ErrCanvasAssetTooLarge
	}
	return data, nil
}

// canvasAssetURL joins a key with the public base.
func canvasAssetURL(ctx context.Context, key string) string {
	path := CanvasAssetURLPath + "/" + strings.TrimLeft(key, "/")
	if base := canvasAssetBase(ctx); base != "" {
		return base + path
	}
	return path
}

// writeCanvasAssetLocalFile writes one asset atomically.
//
// The bytes go to a temporary file next to the target and are renamed into place, so a
// reader can never observe a half-written asset and a crash cannot leave a truncated file
// under the real key.
func writeCanvasAssetLocalFile(key string, data []byte) error {
	full, err := CanvasAssetLocalPath(key)
	if err != nil {
		return err
	}
	dir := filepath.Dir(full)
	if err := ensureCanvasAssetDir(dir); err != nil {
		return err
	}
	maxDisk := CanvasAssetMaxDiskBytes()
	if maxDisk > 0 && canvasAssetLocalDiskBytes(CanvasAssetDir())+int64(len(data)) > maxDisk {
		return ErrCanvasAssetDiskFull
	}
	temp, err := os.CreateTemp(dir, ".canvas-asset-*")
	if err != nil {
		return fmt.Errorf("create canvas asset temp file: %w", err)
	}
	tempName := temp.Name()
	defer func() {
		// A successful rename makes this a no-op.
		_ = os.Remove(tempName)
	}()
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write canvas asset: %w", err)
	}
	if err := temp.Chmod(canvasAssetFilePerm); err != nil {
		_ = temp.Close()
		return fmt.Errorf("set canvas asset permissions: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close canvas asset: %w", err)
	}
	if err := os.Rename(tempName, full); err != nil {
		return fmt.Errorf("publish canvas asset: %w", err)
	}
	adjustCanvasAssetLocalDiskBytes(int64(len(data)))
	return nil
}

// writeCanvasAssetLocalReader streams one asset atomically to local disk without buffering the
// entire file in RAM. If the stream exceeds maxBytes, the temporary file is discarded.
func writeCanvasAssetLocalReader(key string, reader io.Reader, maxBytes int64) (int64, error) {
	full, err := CanvasAssetLocalPath(key)
	if err != nil {
		return 0, err
	}
	dir := filepath.Dir(full)
	if err := ensureCanvasAssetDir(dir); err != nil {
		return 0, err
	}
	maxDisk := CanvasAssetMaxDiskBytes()
	if maxDisk > 0 && canvasAssetLocalDiskBytes(CanvasAssetDir()) >= maxDisk {
		return 0, ErrCanvasAssetDiskFull
	}
	limit := maxBytes
	if limit <= 0 {
		limit = COSMaxUploadBytes()
	}
	temp, err := os.CreateTemp(dir, ".canvas-asset-*")
	if err != nil {
		return 0, fmt.Errorf("create canvas asset temp file: %w", err)
	}
	tempName := temp.Name()
	defer func() {
		// A successful rename makes this a no-op.
		_ = os.Remove(tempName)
	}()
	written, err := io.Copy(temp, io.LimitReader(reader, limit+1))
	if err != nil {
		_ = temp.Close()
		return 0, fmt.Errorf("write canvas asset: %w", err)
	}
	if written == 0 {
		_ = temp.Close()
		return 0, ErrCanvasAssetEmpty
	}
	if written > limit {
		_ = temp.Close()
		return 0, ErrCanvasAssetTooLarge
	}
	if maxDisk > 0 && canvasAssetLocalDiskBytes(CanvasAssetDir())+written > maxDisk {
		_ = temp.Close()
		return 0, ErrCanvasAssetDiskFull
	}
	if err := temp.Chmod(canvasAssetFilePerm); err != nil {
		_ = temp.Close()
		return 0, fmt.Errorf("set canvas asset permissions: %w", err)
	}
	if err := temp.Close(); err != nil {
		return 0, fmt.Errorf("close canvas asset: %w", err)
	}
	if err := os.Rename(tempName, full); err != nil {
		return 0, fmt.Errorf("publish canvas asset: %w", err)
	}
	adjustCanvasAssetLocalDiskBytes(written)
	return written, nil
}

// OpenCanvasAsset opens a stored asset for serving. The caller closes the file.
func OpenCanvasAsset(key string) (*os.File, error) {
	full, err := CanvasAssetLocalPath(key)
	if err != nil {
		return nil, err
	}
	return os.Open(full)
}

// DeleteCanvasAsset removes one stored asset. A missing asset counts as success so a
// repeated sweep stays quiet.
func DeleteCanvasAsset(key string) error {
	if CanvasAssetStorage() == CanvasAssetStorageCOS {
		return COSDeleteObject(context.Background(), key)
	}
	full, err := CanvasAssetLocalPath(key)
	if err != nil {
		return err
	}
	var removedSize int64
	if info, statErr := os.Stat(full); statErr == nil {
		removedSize = info.Size()
	}
	if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("delete canvas asset: %w", err)
	}
	if removedSize > 0 {
		adjustCanvasAssetLocalDiskBytes(-removedSize)
	}
	return nil
}

// SweepCanvasAssets deletes the assets older than ttl and reports what happened.
//
// The COS backend keeps its own listing-based sweep; the local one walks the directory and
// then removes the now-empty month folders so the tree does not grow forever.
func SweepCanvasAssets(ctx context.Context, now time.Time, ttl time.Duration) COSCleanupStats {
	if CanvasAssetStorage() == CanvasAssetStorageCOS {
		return RunCOSAssetCleanupOnce(ctx, now)
	}
	return sweepCanvasAssetsLocal(now, ttl)
}

// sweepCanvasAssetsLocal removes expired files below the asset root.
func sweepCanvasAssetsLocal(now time.Time, ttl time.Duration) COSCleanupStats {
	stats := COSCleanupStats{}
	root := filepath.Clean(CanvasAssetDir())
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return stats
	}
	cutoff := now.Add(-ttl)
	emptied := map[string]bool{}

	walkErr := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			// A disappearing file is not a sweep failure.
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if entry.IsDir() || entry.Name() == "" {
			return nil
		}
		// Reap orphaned temp files left behind by crashed or OOM-killed uploads.
		if strings.HasPrefix(entry.Name(), ".canvas-asset-") {
			if info, infoErr := entry.Info(); infoErr == nil && now.Sub(info.ModTime()) >= orphanCanvasTempMaxAge {
				if removeErr := os.Remove(path); removeErr == nil {
					adjustCanvasAssetLocalDiskBytes(-info.Size())
					emptied[filepath.Dir(path)] = true
				}
			}
			return nil
		}
		relative, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return nil
		}
		key := filepath.ToSlash(relative)
		// Only keys this package could have written are ever considered.
		if !IsCanvasAssetKey(key) {
			return nil
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			return nil
		}
		stats.Scanned++
		if stats.Earliest.IsZero() || info.ModTime().Before(stats.Earliest) {
			stats.Earliest = info.ModTime()
		}
		if info.ModTime().After(cutoff) {
			return nil
		}
		if removeErr := os.Remove(path); removeErr != nil && !os.IsNotExist(removeErr) {
			stats.Failed++
			SysError(LogText("canvas asset cleanup: delete failed for %s: %s", key, removeErr.Error()))
			return nil
		}
		stats.Deleted++
		adjustCanvasAssetLocalDiskBytes(-info.Size())
		emptied[filepath.Dir(path)] = true
		return nil
	})
	if walkErr != nil && !os.IsNotExist(walkErr) {
		SysError(LogText("canvas asset cleanup: walk failed: %s", walkErr.Error()))
		return stats
	}

	removeEmptyCanvasAssetDirs(root, emptied)
	return stats
}

// removeEmptyCanvasAssetDirs prunes the month folders a sweep emptied, and their year
// folders with them. The root itself is kept.
func removeEmptyCanvasAssetDirs(root string, dirs map[string]bool) {
	for dir := range dirs {
		for current := dir; strings.HasPrefix(current, root+string(os.PathSeparator)); current = filepath.Dir(current) {
			entries, err := os.ReadDir(current)
			if err != nil || len(entries) > 0 {
				break
			}
			if err := os.Remove(current); err != nil {
				break
			}
		}
	}
}
