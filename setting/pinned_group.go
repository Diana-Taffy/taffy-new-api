package setting

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
)

const MaxPinnedGroups = 50

var (
	pinnedGroups      = make([]string, 0)
	pinnedGroupsMutex sync.RWMutex
)

func parsePinnedGroupsJSON(jsonStr string) ([]string, error) {
	trimmed := strings.TrimSpace(jsonStr)
	if trimmed == "" {
		return make([]string, 0), nil
	}
	var raw []string
	if err := json.Unmarshal([]byte(trimmed), &raw); err != nil {
		return nil, fmt.Errorf("PinnedGroups must be a JSON array of group names: %w", err)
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
	if len(cleaned) > MaxPinnedGroups {
		return nil, fmt.Errorf("PinnedGroups cannot exceed %d entries", MaxPinnedGroups)
	}
	return cleaned, nil
}

func ValidatePinnedGroupsJSONString(jsonStr string) error {
	_, err := parsePinnedGroupsJSON(jsonStr)
	return err
}

func UpdatePinnedGroupsByJSONString(jsonStr string) error {
	cleaned, err := parsePinnedGroupsJSON(jsonStr)
	if err != nil {
		return err
	}
	pinnedGroupsMutex.Lock()
	defer pinnedGroupsMutex.Unlock()
	pinnedGroups = cleaned
	return nil
}

func PinnedGroups2JSONString() string {
	pinnedGroupsMutex.RLock()
	defer pinnedGroupsMutex.RUnlock()

	jsonBytes, err := common.Marshal(pinnedGroups)
	if err != nil {
		common.SysLog(common.LogText("error marshalling pinned groups: %s", err.Error()))
		return "[]"
	}
	return string(jsonBytes)
}

func GetPinnedGroups() []string {
	pinnedGroupsMutex.RLock()
	defer pinnedGroupsMutex.RUnlock()

	out := make([]string, len(pinnedGroups))
	copy(out, pinnedGroups)
	return out
}

func GetPinnedGroupIndexMap() map[string]int {
	pinnedGroupsMutex.RLock()
	defer pinnedGroupsMutex.RUnlock()

	indexMap := make(map[string]int, len(pinnedGroups))
	for i, name := range pinnedGroups {
		indexMap[name] = i
	}
	return indexMap
}
