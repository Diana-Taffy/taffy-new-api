package router

import (
	"github.com/QuantumNous/new-api/controller"

	"github.com/gin-gonic/gin"
)

// SetCanvasAssetRouter serves locally stored canvas reference assets.
//
// The route is intentionally unauthenticated: the canvas hands the URL to an upstream video
// provider, which fetches the file without a credential. Keys embed 16 random bytes, so a URL
// cannot be guessed, and the handler refuses anything that is not a stored asset key.
func SetCanvasAssetRouter(router *gin.Engine) {
	router.GET("/canvas-assets/*key", controller.ServeCanvasAsset)
	router.HEAD("/canvas-assets/*key", controller.ServeCanvasAsset)
}
