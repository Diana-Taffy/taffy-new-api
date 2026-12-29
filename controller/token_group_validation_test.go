package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// configureTokenGroupValidationTest pins the settings the two middleware gates
// read, arranged so each gate can fail on its own:
//   - usable groups: default, vip, legacy
//   - group ratios:  default, vip, 破甲天卡
//
// so "legacy" is usable but carries no ratio, while "破甲天卡" carries a ratio
// but is not usable for a plain user (it is only auto-added to the usable list
// for the user whose own group it is).
func configureTokenGroupValidationTest(t *testing.T) {
	t.Helper()
	originalMax := setting.GetMaxTokenAutoGroups()
	originalAutoGroups := setting.AutoGroups2JsonString()
	originalUsableGroups := setting.UserUsableGroups2JSONString()
	originalRatios := ratio_setting.GroupRatio2JSONString()
	require.NoError(t, setting.UpdateMaxTokenAutoGroups("5"))
	require.NoError(t, setting.UpdateAutoGroupsByJsonString(`["default","vip"]`))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Default","vip":"VIP","legacy":"Legacy"}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"vip":1,"破甲天卡":1}`))
	t.Cleanup(func() {
		require.NoError(t, setting.UpdateMaxTokenAutoGroups(stringInt(originalMax)))
		require.NoError(t, setting.UpdateAutoGroupsByJsonString(originalAutoGroups))
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(originalUsableGroups))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(originalRatios))
	})
}

// setupTokenGroupValidationUser opens a fresh in-memory database per test and
// seeds one user with the given group.
func setupTokenGroupValidationUser(t *testing.T, group string) *model.User {
	t.Helper()
	db := setupTokenControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.User{}))
	user := &model.User{
		Id:       103,
		Username: "token-group-user",
		Password: "password",
		Group:    group,
		Status:   common.UserStatusEnabled,
	}
	require.NoError(t, db.Create(user).Error)
	return user
}

// newTokenGroupValidationContext mirrors what UserAuth puts on the context for
// the token CRUD routes: the authenticated user id (set by
// newAuthenticatedContext), c.Set("group", user.Group) and the user-group
// context key.
func newTokenGroupValidationContext(t *testing.T, method string, target string, body any, user *model.User) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	ctx, recorder := newAuthenticatedContext(t, method, target, body, user.Id)
	ctx.Set("group", user.Group)
	common.SetContextKey(ctx, constant.ContextKeyUserGroup, user.Group)
	return ctx, recorder
}

// tokenGroupValidationRequest builds a minimal create/update payload bound to
// the given group.
func tokenGroupValidationRequest(name string, group string) map[string]any {
	return map[string]any{
		"name":            name,
		"expired_time":    -1,
		"remain_quota":    0,
		"unlimited_quota": true,
		"group":           group,
	}
}

// TestAddTokenRejectsGroupOutsideUserUsableGroups covers the first middleware
// gate on the create path: a group outside the owner's usable groups must be
// refused before anything is written, with the token-auth message.
func TestAddTokenRejectsGroupOutsideUserUsableGroups(t *testing.T) {
	configureTokenGroupValidationTest(t)
	user := setupTokenGroupValidationUser(t, "default")

	ctx, recorder := newTokenGroupValidationContext(t, http.MethodPost, "/api/token/",
		tokenGroupValidationRequest("forbidden-group", "破甲天卡"), user)
	AddToken(ctx)

	response := decodeAPIResponse(t, recorder)
	assert.False(t, response.Success)
	assert.Equal(t, i18n.MsgAuthTokenGroupForbidden, response.Message)

	var count int64
	require.NoError(t, model.DB.Model(&model.Token{}).Count(&count).Error)
	assert.Zero(t, count, "a rejected token must not be persisted")
}

// TestAddTokenRejectsGroupWithoutGroupRatio covers the second middleware gate: a
// group can be usable and still carry no ratio, which the middleware answers
// with "deprecated". Creating such a token would produce a dead key, so it is
// refused here with the same message.
func TestAddTokenRejectsGroupWithoutGroupRatio(t *testing.T) {
	configureTokenGroupValidationTest(t)
	user := setupTokenGroupValidationUser(t, "default")

	ctx, recorder := newTokenGroupValidationContext(t, http.MethodPost, "/api/token/",
		tokenGroupValidationRequest("deprecated-group", "legacy"), user)
	AddToken(ctx)

	response := decodeAPIResponse(t, recorder)
	assert.False(t, response.Success)
	assert.Equal(t, i18n.MsgAuthTokenGroupDeprecated, response.Message)

	var count int64
	require.NoError(t, model.DB.Model(&model.Token{}).Count(&count).Error)
	assert.Zero(t, count, "a rejected token must not be persisted")
}

// TestAddTokenAcceptsUsableAndImplicitGroups covers the accepted shapes: a group
// from the usable list, the caller's own group (auto-added to the usable list
// even when not configured globally), an empty group (inherit) and the Auto
// pseudo group must all still be creatable.
func TestAddTokenAcceptsUsableAndImplicitGroups(t *testing.T) {
	cases := []struct {
		name       string
		userGroup  string
		tokenGroup string
		expectedDB string
	}{
		{name: "configured group", userGroup: "default", tokenGroup: "vip", expectedDB: "vip"},
		{name: "empty group inherits", userGroup: "default", tokenGroup: "", expectedDB: ""},
		{name: "auto pseudo group", userGroup: "default", tokenGroup: "auto", expectedDB: "auto"},
		{name: "own group outside the global list", userGroup: "破甲天卡", tokenGroup: "破甲天卡", expectedDB: "破甲天卡"},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			configureTokenGroupValidationTest(t)
			user := setupTokenGroupValidationUser(t, test.userGroup)

			ctx, recorder := newTokenGroupValidationContext(t, http.MethodPost, "/api/token/",
				tokenGroupValidationRequest("allowed-group", test.tokenGroup), user)
			AddToken(ctx)

			response := decodeAPIResponse(t, recorder)
			require.True(t, response.Success, response.Message)

			var token model.Token
			require.NoError(t, model.DB.Where("name = ?", "allowed-group").First(&token).Error)
			assert.Equal(t, test.expectedDB, token.Group)
		})
	}
}

// TestAddTokenResolvesUserGroupFromDatabaseWhenContextLacksIt pins the resolver
// used by the validation: when the auth path did not populate the group context
// keys, the owner's group still comes from the database, so a legitimate user is
// not refused.
func TestAddTokenResolvesUserGroupFromDatabaseWhenContextLacksIt(t *testing.T) {
	configureTokenGroupValidationTest(t)
	user := setupTokenGroupValidationUser(t, "破甲天卡")

	// newAuthenticatedContext deliberately sets no group on the context.
	ctx, recorder := newAuthenticatedContext(t, http.MethodPost, "/api/token/",
		tokenGroupValidationRequest("db-fallback-group", "破甲天卡"), user.Id)
	AddToken(ctx)

	response := decodeAPIResponse(t, recorder)
	require.True(t, response.Success, response.Message)

	var token model.Token
	require.NoError(t, model.DB.Where("name = ?", "db-fallback-group").First(&token).Error)
	assert.Equal(t, "破甲天卡", token.Group)
}

// TestUpdateTokenRejectsGroupChangeOutsideUserUsableGroups covers the update
// path: the write is refused and the stored row keeps its previous group.
func TestUpdateTokenRejectsGroupChangeOutsideUserUsableGroups(t *testing.T) {
	configureTokenGroupValidationTest(t)
	user := setupTokenGroupValidationUser(t, "default")
	token := seedToken(t, model.DB, user.Id, "update-group", "update-group-key")

	request := tokenGroupValidationRequest("update-group", "破甲天卡")
	request["id"] = token.Id
	request["status"] = common.TokenStatusEnabled
	ctx, recorder := newTokenGroupValidationContext(t, http.MethodPut, "/api/token/", request, user)
	UpdateToken(ctx)

	response := decodeAPIResponse(t, recorder)
	assert.False(t, response.Success)
	assert.Equal(t, i18n.MsgAuthTokenGroupForbidden, response.Message)

	var stored model.Token
	require.NoError(t, model.DB.First(&stored, token.Id).Error)
	assert.Equal(t, token.Group, stored.Group, "the rejected update must not touch the stored group")
}

// TestUpdateTokenRejectsGroupChangeWithoutGroupRatio is the deprecated-group
// counterpart on the update path.
func TestUpdateTokenRejectsGroupChangeWithoutGroupRatio(t *testing.T) {
	configureTokenGroupValidationTest(t)
	user := setupTokenGroupValidationUser(t, "default")
	token := seedToken(t, model.DB, user.Id, "update-legacy", "update-legacy-key")

	request := tokenGroupValidationRequest("update-legacy", "legacy")
	request["id"] = token.Id
	request["status"] = common.TokenStatusEnabled
	ctx, recorder := newTokenGroupValidationContext(t, http.MethodPut, "/api/token/", request, user)
	UpdateToken(ctx)

	response := decodeAPIResponse(t, recorder)
	assert.False(t, response.Success)
	assert.Equal(t, i18n.MsgAuthTokenGroupDeprecated, response.Message)

	var stored model.Token
	require.NoError(t, model.DB.First(&stored, token.Id).Error)
	assert.Equal(t, token.Group, stored.Group)
}

// TestUpdateTokenKeepsStaleGroupEditable pins the "only validate a real group
// change" rule: after the day pass expires the owner's group is downgraded to
// default while the token keeps "pro", and the web console echoes that stale
// group back on any edit. Renaming or re-quotaing such a token must still work;
// only the group itself stays locked. In the settings pinned by
// configureTokenGroupValidationTest, "pro" is neither usable nor rated, i.e. it
// stands for the day-pass group the owner no longer holds.
func TestUpdateTokenKeepsStaleGroupEditable(t *testing.T) {
	configureTokenGroupValidationTest(t)
	user := setupTokenGroupValidationUser(t, "default")
	token := seedToken(t, model.DB, user.Id, "stale-group", "stale-group-key")
	// A group the owner no longer holds: not usable and without a ratio.
	token.Group = "pro"
	require.NoError(t, model.DB.Save(token).Error)

	request := tokenGroupValidationRequest("renamed-stale", "pro")
	request["id"] = token.Id
	request["status"] = common.TokenStatusEnabled
	request["remain_quota"] = 500
	ctx, recorder := newTokenGroupValidationContext(t, http.MethodPut, "/api/token/", request, user)
	UpdateToken(ctx)

	response := decodeAPIResponse(t, recorder)
	require.True(t, response.Success, response.Message)

	var stored model.Token
	require.NoError(t, model.DB.First(&stored, token.Id).Error)
	assert.Equal(t, "renamed-stale", stored.Name)
	assert.EqualValues(t, 500, stored.RemainQuota)
	assert.Equal(t, "pro", stored.Group, "an unchanged group must stay untouched")
}

// TestUpdateTokenAllowsGroupChangeWhenUsable is the happy path of the update
// branch, so the new check does not break legitimate group changes.
func TestUpdateTokenAllowsGroupChangeWhenUsable(t *testing.T) {
	configureTokenGroupValidationTest(t)
	user := setupTokenGroupValidationUser(t, "default")
	token := seedToken(t, model.DB, user.Id, "update-group-ok", "update-group-ok-key")

	request := tokenGroupValidationRequest("update-group-ok", "vip")
	request["id"] = token.Id
	request["status"] = common.TokenStatusEnabled
	ctx, recorder := newTokenGroupValidationContext(t, http.MethodPut, "/api/token/", request, user)
	UpdateToken(ctx)

	require.True(t, decodeAPIResponse(t, recorder).Success)

	var stored model.Token
	require.NoError(t, model.DB.First(&stored, token.Id).Error)
	assert.Equal(t, "vip", stored.Group)
}

// TestUpdateTokenStatusOnlySkipsGroupValidation pins the branch placement: with
// status_only the group is never written, so an unusable group in the payload
// must not block enabling/disabling a token.
func TestUpdateTokenStatusOnlySkipsGroupValidation(t *testing.T) {
	configureTokenGroupValidationTest(t)
	user := setupTokenGroupValidationUser(t, "default")
	token := seedToken(t, model.DB, user.Id, "status-only-group", "status-only-group-key")

	request := tokenGroupValidationRequest("status-only-group", "破甲天卡")
	request["id"] = token.Id
	request["status"] = common.TokenStatusDisabled
	ctx, recorder := newTokenGroupValidationContext(t, http.MethodPut, "/api/token/?status_only=1", request, user)
	UpdateToken(ctx)

	response := decodeAPIResponse(t, recorder)
	require.True(t, response.Success, response.Message)

	var stored model.Token
	require.NoError(t, model.DB.First(&stored, token.Id).Error)
	assert.Equal(t, token.Group, stored.Group, "status_only must not write the group")
	assert.Equal(t, common.TokenStatusDisabled, stored.Status)
}
