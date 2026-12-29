package common

import (
	"context"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"
)

// Canvas assets are disposable: the canvas uploads a fresh copy of every reference before a
// generation request, so an object older than a few hours is garbage. This sweep removes
// them.
//
// It is deliberately conservative: only keys shaped like a canvas asset are ever deleted, so
// a bucket shared with other data, or a mis-configured prefix, cannot take unrelated objects
// down. A failed page or a failed delete is logged and skipped instead of aborting the run.

const (
	// cosCleanupPageSize is how many objects one listing page requests.
	cosCleanupPageSize = 1000
	// cosCleanupMaxPages bounds one sweep, so a runaway bucket cannot loop forever.
	cosCleanupMaxPages       = 1000
	defaultStudioCOSPrefix   = "studio-assets"
	studioCOSAssetNamePrefix = "ref-"
	studioCOSAssetTTL        = 5 * time.Hour
)

var studioCOSPrefixPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+(?:/[a-zA-Z0-9_-]+)*$`)

// studioCOSPrefix returns a dedicated prefix or an empty string for invalid configuration.
func studioCOSPrefix(canvasPrefix string) string {
	prefix := strings.Trim(strings.TrimSpace(os.Getenv(EnvStudioCOSUploadPrefix)), "/")
	if prefix == "" {
		prefix = defaultStudioCOSPrefix
	}
	if !studioCOSPrefixPattern.MatchString(prefix) || len(prefix) > 256 {
		return ""
	}
	// A prefix listing must not traverse the other feature's configured namespace.
	if strings.HasPrefix(prefix+"/", canvasPrefix+"/") || strings.HasPrefix(canvasPrefix+"/", prefix+"/") {
		return ""
	}
	return prefix
}

// StudioAssetStorageEnabled reports whether studio references can be stored right now.
//
// The local backend keeps them below the canvas root, so the same directory check the
// canvas uses decides whether uploads can be accepted; only the COS backend needs a
// configured bucket.
func StudioAssetStorageEnabled() bool {
	if CanvasAssetStorage() != CanvasAssetStorageCOS {
		return ensureCanvasAssetDir(CanvasAssetDir()) == nil
	}
	setting := loadCOSSetting()
	return setting.configured() && studioCOSPrefix(setting.prefix) != ""
}

// StoreStudioAsset stores one studio reference and returns its key and public URL.
//
// The local backend writes below the shared asset root — the canvas file route already
// serves that tree, and the canvas sweep removes it on the same TTL. The COS backend
// keeps the dedicated studio prefix so the two surfaces stay separable in the bucket.
func StoreStudioAsset(ctx context.Context, ext string, data []byte, mime string) (key, publicURL string, err error) {
	if CanvasAssetStorage() != CanvasAssetStorageCOS {
		key, err = StudioAssetKey(ext)
		if err != nil {
			return "", "", err
		}
		publicURL, err = StoreCanvasAsset(ctx, key, data, mime)
		if err != nil {
			return "", "", err
		}
		return key, publicURL, nil
	}
	setting := loadCOSSetting()
	prefix := studioCOSPrefix(setting.prefix)
	if !setting.configured() || prefix == "" {
		return "", "", fmt.Errorf("studio object storage is not configured or its prefix overlaps with the canvas prefix")
	}
	if !CanvasAssetExtensionAllowed(ext) || ext != strings.ToLower(ext) {
		return "", "", fmt.Errorf("unsupported studio asset extension")
	}
	key, err = cosObjectKey(prefix, studioCOSAssetNamePrefix, ext)
	if err != nil {
		return "", "", err
	}
	publicURL, err = uploadCOSObject(ctx, setting, key, data, mime, "no-store")
	if err != nil {
		return "", "", err
	}
	return key, publicURL, nil
}

// StoreStudioAssetReader streams up to maxBytes of one studio reference and returns its key,
// public URL, and written byte count.
func StoreStudioAssetReader(ctx context.Context, ext string, reader io.Reader, maxBytes int64, mime string) (key, publicURL string, written int64, err error) {
	if CanvasAssetStorage() != CanvasAssetStorageCOS {
		key, err = StudioAssetKey(ext)
		if err != nil {
			return "", "", 0, err
		}
		publicURL, written, err = StoreCanvasAssetReader(ctx, key, reader, maxBytes, mime)
		if err != nil {
			return "", "", 0, err
		}
		return key, publicURL, written, nil
	}
	setting := loadCOSSetting()
	prefix := studioCOSPrefix(setting.prefix)
	if !setting.configured() || prefix == "" {
		return "", "", 0, fmt.Errorf("studio object storage is not configured or its prefix overlaps with the canvas prefix")
	}
	if !CanvasAssetExtensionAllowed(ext) || ext != strings.ToLower(ext) {
		return "", "", 0, fmt.Errorf("unsupported studio asset extension")
	}
	data, err := readBoundedCanvasAsset(reader, maxBytes)
	if err != nil {
		return "", "", 0, err
	}
	key, err = cosObjectKey(prefix, studioCOSAssetNamePrefix, ext)
	if err != nil {
		return "", "", 0, err
	}
	publicURL, err = uploadCOSObject(ctx, setting, key, data, mime, "no-store")
	if err != nil {
		return "", "", 0, err
	}
	return key, publicURL, int64(len(data)), nil
}

// CanvasAssetExtensions lists the extensions a canvas asset may be stored with.
var CanvasAssetExtensions = []string{".png", ".jpg", ".jpeg", ".webp", ".gif", ".mp4", ".mov", ".webm", ".mp3", ".wav", ".m4a"}

// CanvasAssetExtensionAllowed reports whether ext (lowercase, including the dot) is one of
// the extensions a canvas asset may use.
func CanvasAssetExtensionAllowed(ext string) bool {
	lower := strings.ToLower(ext)
	for _, allowed := range CanvasAssetExtensions {
		if lower == allowed {
			return true
		}
	}
	return false
}

// cosAssetKeyPattern matches `<prefix>/YYYY/MM/<namePrefix><32 hex><extension>`.
func cosAssetKeyPattern(prefix, namePrefix string) *regexp.Regexp {
	extensions := make([]string, 0, len(CanvasAssetExtensions))
	for _, ext := range CanvasAssetExtensions {
		extensions = append(extensions, strings.TrimPrefix(ext, "."))
	}
	return regexp.MustCompile(`^` + regexp.QuoteMeta(strings.Trim(prefix, "/")) + `/\d{4}/\d{2}/` + regexp.QuoteMeta(namePrefix) + `[0-9a-f]{32}\.(?:` + strings.Join(extensions, "|") + `)$`)
}

// IsCOSCanvasAssetKey reports whether key has the shape this sweep is allowed to delete.
func IsCOSCanvasAssetKey(key string) bool {
	return cosAssetKeyPattern(COSUploadPrefix(), "").MatchString(key)
}

// COSCleanupStats summarises one sweep. It carries counts and the oldest timestamp only:
// the log line must stay free of keys and credentials.
type COSCleanupStats struct {
	Scanned  int
	Deleted  int
	Failed   int
	Earliest time.Time
}

// RunCOSAssetCleanupOnce removes the expired canvas assets of one sweep.
func RunCOSAssetCleanupOnce(ctx context.Context, now time.Time) COSCleanupStats {
	setting := loadCOSSetting()
	if !setting.configured() {
		return COSCleanupStats{}
	}
	return sweepCOSAssets(ctx, now, cosAssetTTL(), setting.prefix, "", "canvas")
}

// RunStudioCOSAssetCleanupOnce removes only studio references at least five hours old.
func RunStudioCOSAssetCleanupOnce(ctx context.Context, now time.Time) COSCleanupStats {
	setting := loadCOSSetting()
	prefix := studioCOSPrefix(setting.prefix)
	if !setting.configured() || prefix == "" {
		return COSCleanupStats{}
	}
	return sweepCOSAssets(ctx, now, studioCOSAssetTTL, prefix, studioCOSAssetNamePrefix, "studio")
}

func sweepCOSAssets(ctx context.Context, now time.Time, ttl time.Duration, prefix, namePrefix, scope string) COSCleanupStats {
	stats := COSCleanupStats{}
	keyPattern := cosAssetKeyPattern(prefix, namePrefix)
	cutoff := now.Add(-ttl)
	marker := ""

	for page := 0; page < cosCleanupMaxPages; page++ {
		result, err := COSListObjects(ctx, prefix+"/", marker, cosCleanupPageSize)
		if err != nil {
			// One bad round must not stop the task: the next tick retries.
			if scope == "canvas" {
				SysError(LogText("canvas asset cleanup: list page failed: %s", err.Error()))
			} else {
				SysError(LogText("studio asset cleanup: list page failed"))
			}
			return stats
		}

		for _, object := range result.Objects {
			stats.Scanned++
			if stats.Earliest.IsZero() || object.LastModified.Before(stats.Earliest) {
				stats.Earliest = object.LastModified
			}
			if !keyPattern.MatchString(object.Key) || object.LastModified.After(cutoff) {
				continue
			}
			if err := COSDeleteObject(ctx, object.Key); err != nil {
				stats.Failed++
				if scope == "canvas" {
					SysError(LogText("canvas asset cleanup: delete failed for %s: %s", object.Key, err.Error()))
				} else {
					SysError(LogText("studio asset cleanup: delete failed"))
				}
				continue
			}
			stats.Deleted++
		}

		if !result.IsTruncated || result.NextMarker == "" || result.NextMarker == marker {
			break
		}
		marker = result.NextMarker
	}
	return stats
}
