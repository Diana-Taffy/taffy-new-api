package service

import (
	"testing"

	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// configureGroupUsableTest pins the global usable-group / group-ratio settings
// that GroupInUserUsableGroups reads and restores them afterwards, so this file
// never leaks state into other tests of the package.
func configureGroupUsableTest(t *testing.T) {
	t.Helper()
	originalUsableGroups := setting.UserUsableGroups2JSONString()
	originalRatios := ratio_setting.GroupRatio2JSONString()
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Default","vip":"VIP"}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"vip":1}`))
	t.Cleanup(func() {
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(originalUsableGroups))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(originalRatios))
	})
}

// TestGroupInUserUsableGroupsBounds covers the edges the token create/update
// validation relies on: only configured groups plus the caller's own group are
// usable, and an empty group name is never usable (it means "inherit").
func TestGroupInUserUsableGroupsBounds(t *testing.T) {
	cases := []struct {
		name      string
		userGroup string
		groupName string
		want      bool
	}{
		{
			name:      "empty group name is never usable",
			userGroup: "default",
			groupName: "",
			want:      false,
		},
		{
			name:      "group in the global usable list",
			userGroup: "default",
			groupName: "vip",
			want:      true,
		},
		{
			name:      "group missing from the global usable list",
			userGroup: "default",
			groupName: "破甲天卡",
			want:      false,
		},
		{
			name:      "user's own group is usable even when not configured globally",
			userGroup: "破甲天卡",
			groupName: "破甲天卡",
			want:      true,
		},
		{
			name:      "configured group stays usable for a user outside the list",
			userGroup: "破甲天卡",
			groupName: "vip",
			want:      true,
		},
		{
			name:      "another unconfigured group is still not usable",
			userGroup: "破甲天卡",
			groupName: "svip",
			want:      false,
		},
		{
			name:      "empty user group only sees the global list",
			userGroup: "",
			groupName: "default",
			want:      true,
		},
		{
			name:      "empty user group cannot use an arbitrary group",
			userGroup: "",
			groupName: "破甲天卡",
			want:      false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			configureGroupUsableTest(t)
			assert.Equal(t, tc.want, GroupInUserUsableGroups(tc.userGroup, tc.groupName))
		})
	}
}

// TestGroupInUserUsableGroupsIsCaseSensitive pins that the check is an exact map
// lookup: a differently cased group name is not a substitute for the real one.
func TestGroupInUserUsableGroupsIsCaseSensitive(t *testing.T) {
	configureGroupUsableTest(t)

	assert.True(t, GroupInUserUsableGroups("default", "vip"))
	assert.False(t, GroupInUserUsableGroups("default", "VIP"))
	assert.False(t, GroupInUserUsableGroups("default", "默认"))
}
