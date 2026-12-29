package router

import (
	"embed"
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-contrib/gzip"
	"github.com/gin-contrib/static"
	"github.com/gin-gonic/gin"
)

// WebAssets holds the embedded dashboard frontend assets.
type WebAssets struct {
	BuildFS   embed.FS
	IndexPage []byte
}

// canvasAppPrefix is the mount point of the embedded infinite-canvas app. The canvas is
// built with VITE_BASE=/canvas-app/ and copied into web/dist/canvas-app, so it is served
// from the same embedded filesystem as the console. Keep it in sync with the frontend
// constant `CANVAS_APP_PATH` and with the build script in the makefile.
const canvasAppPrefix = "/canvas-app"

// canvasAppStaticExts lists extensions that identify an asset request inside the canvas
// app. A miss on one of these must stay a 404: answering with the HTML shell and status
// 200 would surface as a confusing MIME error when a stale bundle is requested.
var canvasAppStaticExts = map[string]bool{
	".js":    true,
	".mjs":   true,
	".css":   true,
	".map":   true,
	".json":  true,
	".txt":   true,
	".png":   true,
	".jpg":   true,
	".jpeg":  true,
	".gif":   true,
	".svg":   true,
	".webp":  true,
	".ico":   true,
	".woff":  true,
	".woff2": true,
	".ttf":   true,
	".mp3":   true,
	".mp4":   true,
	".wasm":  true,
}

// isCanvasAppShellPath reports whether the request addresses the canvas HTML shell rather
// than a static file or a client-side route.
func isCanvasAppShellPath(urlPath string) bool {
	return urlPath == canvasAppPrefix || urlPath == canvasAppPrefix+"/" || urlPath == canvasAppPrefix+"/index.html"
}

// isCanvasAppAssetPath reports whether a canvas-app request addresses a static file
// rather than a client-side route.
func isCanvasAppAssetPath(urlPath string) bool {
	if strings.HasPrefix(urlPath, canvasAppPrefix+"/assets/") {
		return true
	}
	return canvasAppStaticExts[strings.ToLower(path.Ext(urlPath))]
}

// loadCanvasAppIndex reads the canvas shell out of the embedded filesystem.
//
// The shell is read from the filesystem instead of reusing the console index page: the
// two documents live at different bases and reference different bundles. A nil result
// means the canvas bundle was not built into this binary, and canvas routes then fall
// back to a plain 404 instead of returning the console app.
func loadCanvasAppIndex(frontendFS static.ServeFileSystem) []byte {
	file, err := frontendFS.Open(canvasAppPrefix + "/index.html")
	if err != nil {
		return nil
	}
	defer file.Close()
	index, err := io.ReadAll(file)
	if err != nil {
		return nil
	}
	return index
}

// serveCanvasAppShell writes the canvas shell document.
//
// Static files get a week-long Cache-Control from `middleware.Cache`, but the shell
// references content-hashed bundles that change on every build, so it must always be
// revalidated. Client-side routes reuse this writer for the same reason.
func serveCanvasAppShell(c *gin.Context, index []byte) {
	c.Header("Cache-Control", "no-cache")
	c.Data(http.StatusOK, "text/html; charset=utf-8", index)
}

// canvasAppShellMiddleware answers the shell paths before the static file server runs, so
// `/canvas-app/` and `/canvas-app/index.html` are served directly instead of being
// redirected by the file server (which would send `/canvas-app/index.html` to `./`).
func canvasAppShellMiddleware(index []byte) gin.HandlerFunc {
	return func(c *gin.Context) {
		if index != nil && isCanvasAppShellPath(c.Request.URL.Path) {
			serveCanvasAppShell(c, index)
			c.Abort()
			return
		}
		c.Next()
	}
}

func SetWebRouter(router *gin.Engine, assets WebAssets, pluginDispatcher gin.HandlerFunc) {
	frontendFS := common.EmbedFolder(assets.BuildFS, "web/dist")
	canvasAppIndex := loadCanvasAppIndex(frontendFS)
	compress := gzip.Gzip(gzip.DefaultCompression)
	compressMissingFile := func(c *gin.Context) {
		// ServeFrontendFiles sends build files already compressed.
		if !frontendFS.Exists("/", c.Request.URL.Path) {
			compress(c)
		}
	}

	// The embedded canvas app is a second SPA on this origin. It is mounted as a real
	// route instead of being handled by NoRoute because gin redirects every unmatched
	// path that ends with a slash to its slash-less form, which would bounce
	// `/canvas-app/` against the file server's directory redirect forever.
	canvasRoute := router.Group(canvasAppPrefix)
	canvasRoute.Use(
		pluginDispatcher,
		middleware.RouteTag("web"),
		compressMissingFile,
		middleware.AccessTokenAudit(),
		middleware.GlobalWebRateLimit(frontendFS),
		middleware.Cache(),
		canvasAppShellMiddleware(canvasAppIndex),
		middleware.ServeFrontendFiles(frontendFS),
	)
	canvasRoute.GET("/*filepath", func(c *gin.Context) {
		if canvasAppIndex == nil || isCanvasAppAssetPath(c.Request.URL.Path) {
			controller.RelayNotFound(c)
			return
		}
		serveCanvasAppShell(c, canvasAppIndex)
	})

	router.NoRoute(
		pluginDispatcher,
		middleware.RouteTag("web"),
		compressMissingFile,
		middleware.AccessTokenAudit(),
		middleware.GlobalWebRateLimit(frontendFS),
		middleware.Cache(),
		middleware.ServeFrontendFiles(frontendFS),
		func(c *gin.Context) {
			if strings.HasPrefix(c.Request.RequestURI, "/v1") || strings.HasPrefix(c.Request.RequestURI, "/api") || strings.HasPrefix(c.Request.RequestURI, "/assets") {
				controller.RelayNotFound(c)
				return
			}
			c.Header("Cache-Control", "no-cache")
			c.Data(http.StatusOK, "text/html; charset=utf-8", assets.IndexPage)
		},
	)
}
