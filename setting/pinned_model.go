package setting

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
)

const MaxPinnedModels = 100

var (
	pinnedModels      = make([]string, 0)
	pinnedModelsMutex sync.RWMutex
)

func parsePinnedModelsJSON(jsonStr string) ([]string, error) {
	trimmed := strings.TrimSpace(jsonStr)
	if trimmed == "" {
		return make([]string, 0), nil
	}
	var raw []string
	if err := json.Unmarshal([]byte(trimmed), &raw); err != nil {
		return nil, fmt.Errorf("PinnedModels must be a JSON array of model names: %w", err)
	}
	seen := make(map[string]struct{}, len(raw))
	cleaned := make([]string, 0, len(raw))
	for _, item := range raw {
		name := strings.TrimSpace(item)
		if name == "" {
			continue
		}
		if _, exists := seen[name]; exists {
			continue
		}
		seen[name] = struct{}{}
		cleaned = append(cleaned, name)
	}
	if len(cleaned) > MaxPinnedModels {
		return nil, fmt.Errorf("PinnedModels cannot exceed %d entries", MaxPinnedModels)
	}
	return cleaned, nil
}

func ValidatePinnedModelsJSONString(jsonStr string) error {
	_, err := parsePinnedModelsJSON(jsonStr)
	return err
}

func UpdatePinnedModelsByJSONString(jsonStr string) error {
	cleaned, err := parsePinnedModelsJSON(jsonStr)
	if err != nil {
		return err
	}
	pinnedModelsMutex.Lock()
	defer pinnedModelsMutex.Unlock()
	pinnedModels = cleaned
	return nil
}

func PinnedModels2JSONString() string {
	pinnedModelsMutex.RLock()
	defer pinnedModelsMutex.RUnlock()

	jsonBytes, err := common.Marshal(pinnedModels)
	if err != nil {
		common.SysLog(common.LogText("error marshalling pinned models: %s", err.Error()))
		return "[]"
	}
	return string(jsonBytes)
}

func GetPinnedModels() []string {
	pinnedModelsMutex.RLock()
	defer pinnedModelsMutex.RUnlock()

	out := make([]string, len(pinnedModels))
	copy(out, pinnedModels)
	return out
}
