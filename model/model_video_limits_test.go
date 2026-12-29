package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func intPtr(v int) *int { return &v }

func TestVideoLimitsValidation(t *testing.T) {
	valid := &VideoLimits{
		MaxReferenceImages: intPtr(30),
		MaxReferenceVideos: intPtr(0),
		MaxReferenceAudios: intPtr(10),
		MinSeconds:         intPtr(4),
		MaxSeconds:         intPtr(30),
		MaxPromptLength:    intPtr(18000),
	}
	require.NoError(t, valid.Validate())
	require.False(t, valid.IsEmpty())

	cloned := valid.Clone()
	require.NotNil(t, cloned)
	require.Equal(t, 0, *cloned.MaxReferenceVideos)
	require.Equal(t, 18000, *cloned.MaxPromptLength)

	badNeg := &VideoLimits{MaxReferenceVideos: intPtr(-1)}
	require.Error(t, badNeg.Validate())

	badRange := &VideoLimits{MinSeconds: intPtr(30), MaxSeconds: intPtr(4)}
	require.Error(t, badRange.Validate())

	badPrompt := &VideoLimits{MaxPromptLength: intPtr(0)}
	require.Error(t, badPrompt.Validate())

	empty := &VideoLimits{}
	require.True(t, empty.IsEmpty())
	require.NoError(t, empty.Validate())
	require.Nil(t, empty.Clone())
}

func TestModelPrepareAndAfterFindVideoLimits(t *testing.T) {
	m := &Model{
		ModelName: "特价seedance-2.5",
		VideoLimits: &VideoLimits{
			MaxReferenceImages: intPtr(30),
			MaxReferenceVideos: intPtr(0),
			MaxReferenceAudios: intPtr(10),
			MinSeconds:         intPtr(4),
			MaxSeconds:         intPtr(30),
			MaxPromptLength:    intPtr(18000),
		},
	}
	require.NoError(t, m.PrepareVideoLimits())
	require.Contains(t, m.VideoLimitsJSON, `"max_reference_videos":0`)
	require.Contains(t, m.VideoLimitsJSON, `"max_prompt_length":18000`)

	loaded := &Model{VideoLimitsJSON: m.VideoLimitsJSON}
	require.NoError(t, loaded.AfterFind(nil))
	require.NotNil(t, loaded.VideoLimits)
	require.NotNil(t, loaded.VideoLimits.MaxReferenceVideos)
	require.Equal(t, 0, *loaded.VideoLimits.MaxReferenceVideos)
	require.Equal(t, 30, *loaded.VideoLimits.MaxReferenceImages)

	// Clearing all limits resets persisted JSON cleanly.
	loaded.VideoLimits = &VideoLimits{}
	require.NoError(t, loaded.PrepareVideoLimits())
	require.Nil(t, loaded.VideoLimits)
	require.Equal(t, "", loaded.VideoLimitsJSON)
}
