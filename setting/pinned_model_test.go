package setting

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPinnedModelsUpdateAndOrder(t *testing.T) {
	original := PinnedModels2JSONString()
	t.Cleanup(func() {
		_ = UpdatePinnedModelsByJSONString(original)
	})

	require.NoError(t, UpdatePinnedModelsByJSONString(`["特价seedance-2.5", "  yb-seedance-2.0-fast ", "特价seedance-2.5", ""]`))
	assert.Equal(t, []string{"特价seedance-2.5", "yb-seedance-2.0-fast"}, GetPinnedModels())
	assert.Equal(t, `["特价seedance-2.5","yb-seedance-2.0-fast"]`, PinnedModels2JSONString())

	require.NoError(t, UpdatePinnedModelsByJSONString(""))
	assert.Empty(t, GetPinnedModels())
}

func TestPinnedModelsValidation(t *testing.T) {
	assert.Error(t, ValidatePinnedModelsJSONString(`{"m": 1}`))
	assert.Error(t, ValidatePinnedModelsJSONString(`[42]`))

	tooMany := make([]string, MaxPinnedModels+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf(`"m%d"`, i)
	}
	assert.Error(t, ValidatePinnedModelsJSONString("["+strings.Join(tooMany, ",")+"]"))
}
