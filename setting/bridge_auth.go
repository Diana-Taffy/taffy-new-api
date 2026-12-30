package setting

import (
	"errors"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	DefaultNewCanvasURL = "https://huabu.taffcloud.xyz"
	BridgeTokenName     = "yingce-canvas-bridge"
	BridgeTokenTTL      = 24 * time.Hour
	BridgeMaxClockSkew  = 60 * time.Second
)

// BridgeAllowedScopes defines the strict least-privilege PAT scopes issued to
// the isolated open-ai-canvas companion app. It intentionally excludes profile
// mutation, account security / 2FA / passkey / session management, and every
// administrative permission.
var BridgeAllowedScopes = []string{
	"profile:read",
	"api_key:read",
	"api_key:reveal",
	"api_key:write",
	"wallet:read",
	"wallet:write",
}

var (
	bridgeConfigMu sync.RWMutex
	newCanvasURL   = initNewCanvasURL()
)

func initNewCanvasURL() string {
	if envURL, ok := os.LookupEnv("NEW_CANVAS_URL"); ok {
		return strings.TrimSpace(envURL)
	}
	return DefaultNewCanvasURL
}

// GetBridgeAuthSecret returns the HMAC shared secret used to authenticate
// server-to-server bridge login requests from open-ai-canvas.
// Fail-closed: an empty secret disables the bridge endpoint completely.
func GetBridgeAuthSecret() string {
	return strings.TrimSpace(os.Getenv("BRIDGE_AUTH_SECRET"))
}

func GetNewCanvasURL() string {
	bridgeConfigMu.RLock()
	defer bridgeConfigMu.RUnlock()
	return newCanvasURL
}

func ValidateNewCanvasURL(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return errors.New("NewCanvasURL must be a valid http(s) URL or empty")
	}
	return nil
}

func UpdateNewCanvasURL(raw string) error {
	if err := ValidateNewCanvasURL(raw); err != nil {
		return err
	}
	bridgeConfigMu.Lock()
	newCanvasURL = strings.TrimSpace(raw)
	bridgeConfigMu.Unlock()
	return nil
}
