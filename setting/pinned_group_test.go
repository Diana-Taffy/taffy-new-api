package setting

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPinnedGroupsUpdateAndOrder(t *testing.T) {
	original := PinnedGroups2JSONString()
	t.Cleanup(func() {
		_ = UpdatePinnedGroupsByJSONString(original)
	})

	require.NoError(t, UpdatePinnedGroupsByJSONString(`["ChatGPT-pro组", "  Claude-max ", "ChatGPT-pro组", "", "DS官key破甲分组"]`))

	assert.Equal(t, []string{"ChatGPT-pro组", "Claude-max", "DS官key破甲分组"}, GetPinnedGroups())
	idx := GetPinnedGroupIndexMap()
	assert.Equal(t, 0, idx["ChatGPT-pro组"])
	assert.Equal(t, 1, idx["Claude-max"])
	assert.Equal(t, 2, idx["DS官key破甲分组"])
	assert.Equal(t, `["ChatGPT-pro组","Claude-max","DS官key破甲分组"]`, PinnedGroups2JSONString())

	require.NoError(t, UpdatePinnedGroupsByJSONString(""))
	assert.Empty(t, GetPinnedGroups())
	assert.Equal(t, "[]", PinnedGroups2JSONString())
}

func TestPinnedGroupsValidation(t *testing.T) {
	assert.Error(t, ValidatePinnedGroupsJSONString(`{"default": true}`))
	assert.Error(t, ValidatePinnedGroupsJSONString(`[123]`))

	tooMany := make([]string, MaxPinnedGroups+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf(`"g%d"`, i)
	}
	assert.Error(t, ValidatePinnedGroupsJSONString("["+strings.Join(tooMany, ",")+"]"))
}
