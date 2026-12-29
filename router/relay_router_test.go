package router

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/plugins"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestListModelsSupportsOpenAIAndGeminiAuthentication(t *testing.T) {
	setupRelayRouterTestDB(t)

	user := model.User{
		Username: "models-user",
		Status:   common.UserStatusEnabled,
		Group:    "default",
		Quota:    100,
	}
	require.NoError(t, model.DB.Create(&user).Error)
	require.NoError(t, model.DB.Create(&model.Token{
		UserId:         user.Id,
		Key:            "modelstestkey",
		Status:         common.TokenStatusEnabled,
		ExpiredTime:    -1,
		UnlimitedQuota: true,
	}).Error)

	engine := gin.New()
	SetRelayRouter(engine)

	tests := []struct {
		name           string
		path           string
		headerName     string
		expectedObject string
		expectedField  string
	}{
		{
			name:           "OpenAI bearer token",
			path:           "/v1/models",
			headerName:     "Authorization",
			expectedObject: "list",
			expectedField:  "data",
		},
		{
			name:          "Gemini API key header",
			path:          "/v1/models",
			headerName:    "x-goog-api-key",
			expectedField: "models",
		},
		{
			name:          "Gemini API key query",
			path:          "/v1/models?key=modelstestkey",
			expectedField: "models",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, test.path, nil)
			if test.headerName != "" {
				value := "modelstestkey"
				if test.headerName == "Authorization" {
					value = "Bearer " + value
				}
				request.Header.Set(test.headerName, value)
			}

			engine.ServeHTTP(recorder, request)

			require.Equal(t, http.StatusOK, recorder.Code)
			var payload map[string]any
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
			assert.Contains(t, payload, test.expectedField)
			assert.NotContains(t, payload, "error")
			if test.expectedObject != "" {
				assert.Equal(t, test.expectedObject, payload["object"])
			}
		})
	}
}

func TestGeminiRelayHandsLongRunningPredictionToPluginRoute(t *testing.T) {
	setupRelayRouterTestDB(t)
	require.NoError(t, i18n.Init())
	user := model.User{Username: "veo-user", Status: common.UserStatusEnabled, Group: "default", Quota: 100}
	require.NoError(t, model.DB.Create(&user).Error)
	require.NoError(t, model.DB.Create(&model.Token{UserId: user.Id, Key: "veotestkey", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true}).Error)

	engine := gin.New()
	SetRelayRouter(engine)
	source, err := plugins.Source("google")
	require.NoError(t, err)
	registry := jsplugin.NewRegistry()
	_, err = registry.RegisterFactory(source, jsplugin.Options{Key: "google"})
	require.NoError(t, err)
	// The plugin route authenticates as in production, then names itself.
	handlers := func(generation *jsplugin.RoutingGeneration, group jsplugin.RouteGroup) []gin.HandlerFunc {
		production := productionPluginRouteHandlers(generation, group)
		return []gin.HandlerFunc{production[0], production[1], production[2], func(c *gin.Context) {
			c.String(http.StatusOK, "plugin %s for user %d", group.Bindings[0].Plugin.Meta.Key, c.GetInt("id"))
		}}
	}
	require.NoError(t, registry.SetGenerationPreparer(newPluginGenerationBuilder(engine.Routes(), nil, handlers).prepare))
	require.Empty(t, registry.RoutingErrors())
	previousRegistry := defaultPluginDispatcher.registry
	defaultPluginDispatcher.registry = registry
	t.Cleanup(func() { defaultPluginDispatcher.registry = previousRegistry })
	engine.NoRoute(defaultPluginDispatcher.dispatch)

	for _, testCase := range []struct {
		method   string
		path     string
		toPlugin bool
	}{
		{method: http.MethodPost, path: "/v1beta/models/veo-3.1-generate-preview:predictLongRunning", toPlugin: true},
		{method: http.MethodGet, path: "/v1beta/models/veo-3.1-generate-preview/operations/task_sample", toPlugin: true},
		{method: http.MethodPost, path: "/v1beta/models/gemini-2.5-flash:generateContent"},
	} {
		t.Run(testCase.path, func(t *testing.T) {
			request := httptest.NewRequest(testCase.method, testCase.path, strings.NewReader(`{}`))
			request.Header.Set("x-goog-api-key", "veotestkey")
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, request)

			if testCase.toPlugin {
				assert.Equal(t, fmt.Sprintf("plugin google for user %d", user.Id), recorder.Body.String())
				return
			}
			// The relay looks for a Gemini channel serving the model; there is none.
			assert.Equal(t, http.StatusNotFound, recorder.Code)
			assert.Contains(t, recorder.Body.String(), `"code":"model_not_found"`)
		})
	}
}

func TestStudioReferenceUploadRequiresTokenAndValidMedia(t *testing.T) {
	setupRelayRouterTestDB(t)
	require.NoError(t, i18n.Init())
	t.Setenv(common.EnvCOSSecretID, "test-id")
	t.Setenv(common.EnvCOSSecretKey, "test-secret")
	t.Setenv(common.EnvCOSBucket, "test-bucket-1250000000")
	t.Setenv(common.EnvCOSRegion, "ap-guangzhou")
	t.Setenv(common.EnvCOSUploadPrefix, "canvas")
	t.Setenv(common.EnvStudioCOSUploadPrefix, "studio-assets")
	t.Setenv(common.EnvCOSMaxBytes, "64")
	t.Setenv(common.EnvCOSPublicBase, "https://assets.example.test/")
	t.Setenv(common.EnvCanvasAssetStorage, common.CanvasAssetStorageCOS)

	const png = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89"
	previousTransport := http.DefaultTransport
	var uploadedKey string
	http.DefaultTransport = studioUploadTestTransport(func(req *http.Request) (*http.Response, error) {
		assert.Empty(t, uploadedKey, "only the valid request may reach COS")
		assert.Equal(t, http.MethodPut, req.Method)
		assert.Equal(t, "test-bucket-1250000000.cos.ap-guangzhou.myqcloud.com", req.Host)
		assert.Equal(t, "image/png", req.Header.Get("Content-Type"))
		assert.Contains(t, req.Header.Get("Authorization"), "q-ak=test-id")
		data, err := io.ReadAll(req.Body)
		assert.NoError(t, err)
		assert.Equal(t, png, string(data))
		uploadedKey = strings.TrimPrefix(req.URL.Path, "/")
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = previousTransport })

	user := model.User{Username: "studio-user", Status: common.UserStatusEnabled, Group: "default", Quota: 100, AffCode: "studio1"}
	require.NoError(t, model.DB.Create(&user).Error)
	zeroUser := model.User{Username: "studio-zero-user", Status: common.UserStatusEnabled, Group: "default", Quota: 0, AffCode: "studio0"}
	require.NoError(t, model.DB.Create(&zeroUser).Error)
	require.NoError(t, model.DB.Create(&model.Token{UserId: user.Id, Key: "studiotesttoken", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true}).Error)
	require.NoError(t, model.DB.Create(&model.Token{UserId: user.Id, Key: "studioexpiredtoken", Status: common.TokenStatusEnabled, ExpiredTime: 1, UnlimitedQuota: true}).Error)
	require.NoError(t, model.DB.Create(&model.Token{UserId: zeroUser.Id, Key: "studiozerotoken", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true}).Error)

	engine := gin.New()
	SetRelayRouter(engine)
	for _, tc := range []struct {
		name, token, query, file, mime, content string
		status                                  int
		code                                    string
	}{
		{name: "missing key", status: http.StatusUnauthorized},
		{name: "query cannot authenticate", query: "?key=sk-studiotesttoken", status: http.StatusUnauthorized},
		{name: "expired key", token: "studioexpiredtoken", status: http.StatusUnauthorized},
		{name: "zero quota user rejected", token: "studiozerotoken", file: "user-file.png", mime: "image/png", content: png, status: http.StatusForbidden, code: "insufficient_quota"},
		{name: "invalid multipart", token: "studiotesttoken", status: http.StatusBadRequest, code: "invalid_request"},
		{name: "disallowed markup", token: "studiotesttoken", file: "image.png", mime: "image/png", content: "<svg xmlns='dummy'/>", status: http.StatusUnsupportedMediaType, code: "unsupported_media_type"},
		{name: "non-media bytes", token: "studiotesttoken", file: "image.png", mime: "image/png", content: "MZ\x90\x00", status: http.StatusUnsupportedMediaType, code: "unsupported_media_type"},
		{name: "too large", token: "studiotesttoken", file: "image.png", mime: "image/png", content: strings.Repeat("x", 65), status: http.StatusRequestEntityTooLarge, code: "payload_too_large"},
		{name: "mismatched MIME", token: "studiotesttoken", file: "image.png", mime: "video/mp4", content: png, status: http.StatusUnsupportedMediaType, code: "unsupported_media_type"},
		{name: "valid upload", token: "studiotesttoken", file: "user-file.png", mime: "image/png", content: png, status: http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			if tc.file != "" {
				part, err := form.CreatePart(map[string][]string{
					"Content-Disposition": {`form-data; name="file"; filename="` + tc.file + `"`},
					"Content-Type":        {tc.mime},
				})
				require.NoError(t, err)
				_, err = part.Write([]byte(tc.content))
				require.NoError(t, err)
			}
			require.NoError(t, form.Close())
			req := httptest.NewRequest(http.MethodPost, "/v1/studio/assets"+tc.query, &body)
			req.Header.Set("Content-Type", form.FormDataContentType())
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer sk-"+tc.token)
			}
			response := httptest.NewRecorder()
			engine.ServeHTTP(response, req)
			require.Equal(t, tc.status, response.Code)
			if tc.code != "" {
				var payload struct {
					Error struct{ Code string }
				}
				require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
				assert.Equal(t, tc.code, payload.Error.Code)
			}
			if tc.status == http.StatusOK {
				var payload struct {
					Success bool
					Data    struct {
						URL, Key, Mime string
						Size           int
					}
				}
				require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
				assert.True(t, payload.Success)
				assert.Regexp(t, `^studio-assets/\d{4}/\d{2}/ref-[a-f0-9]{32}\.png$`, payload.Data.Key)
				assert.Equal(t, uploadedKey, payload.Data.Key)
				assert.Equal(t, "https://assets.example.test/"+uploadedKey, payload.Data.URL)
				assert.Equal(t, "image/png", payload.Data.Mime)
				assert.Equal(t, len(png), payload.Data.Size)
			}
		})
	}
}

type studioUploadTestTransport func(*http.Request) (*http.Response, error)

func (f studioUploadTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func setupRelayRouterTestDB(t *testing.T) {
	t.Helper()

	gin.SetMode(gin.TestMode)
	originalIsMasterNode := common.IsMasterNode
	originalRedisEnabled := common.RedisEnabled
	originalSQLitePath := common.SQLitePath
	originalMainDatabaseType := common.MainDatabaseType()
	originalLogDatabaseType := common.LogDatabaseType()
	originalSQLDSN, hadSQLDSN := os.LookupEnv("SQL_DSN")

	common.IsMasterNode = false
	common.RedisEnabled = false
	common.SQLitePath = fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	require.NoError(t, os.Setenv("SQL_DSN", "local"))
	require.NoError(t, model.InitDB())
	model.LOG_DB = model.DB
	require.NoError(t, model.DB.AutoMigrate(&model.User{}, &model.Token{}, &model.Ability{}, &model.UserSubscription{}))

	t.Cleanup(func() {
		if sqlDB, err := model.DB.DB(); err == nil {
			_ = sqlDB.Close()
		}
		common.IsMasterNode = originalIsMasterNode
		common.RedisEnabled = originalRedisEnabled
		common.SQLitePath = originalSQLitePath
		common.SetDatabaseTypes(originalMainDatabaseType, originalLogDatabaseType)
		if hadSQLDSN {
			require.NoError(t, os.Setenv("SQL_DSN", originalSQLDSN))
		} else {
			require.NoError(t, os.Unsetenv("SQL_DSN"))
		}
	})
}
