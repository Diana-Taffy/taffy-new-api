package middleware

import (
	"fmt"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// concurrencyLimitCode is the machine-readable error code of a rejected
// concurrency claim. The dashboard maps it to a dedicated dialog.
const concurrencyLimitCode = "concurrency_limit_exceeded"

// ConcurrencyGuard enforces the concurrency allowance of the user's day pass on
// the routes that really start an inference.
//
// It must only be mounted on the routes that submit work, never on a group that
// also carries polling/query routes: a poll is not an inference and must not
// consume a slot.
//
// The release is deferred before c.Next(), so a panic, a client disconnect and
// a closed SSE stream all return the slot (design D4).
func ConcurrencyGuard() gin.HandlerFunc {
	return func(c *gin.Context) {
		slot, limitErr := service.AcquireConcurrencySlot(c)
		if limitErr != nil {
			abortWithConcurrencyLimit(c, limitErr)
			return
		}
		if slot != nil {
			defer service.ReleaseConcurrencySlot(slot)
		}
		c.Next()
	}
}

// abortWithConcurrencyLimit rejects the request with 429 and the standard relay
// error envelope plus the numbers the client needs to explain the rejection.
func abortWithConcurrencyLimit(c *gin.Context, limitErr *service.ConcurrencyLimitError) {
	if limitErr == nil {
		limitErr = &service.ConcurrencyLimitError{}
	}
	message := fmt.Sprintf(
		"Concurrency limit reached: %d of %d slots are in use. Wait for a running task or request to finish.",
		limitErr.InUse,
		limitErr.Limit,
	)
	c.JSON(http.StatusTooManyRequests, gin.H{
		"error": gin.H{
			"message":   common.MessageWithRequestId(message, c.GetString(common.RequestIdKey)),
			"type":      "new_api_error",
			"code":      concurrencyLimitCode,
			"limit":     limitErr.Limit,
			"in_use":    limitErr.InUse,
			"expire_at": limitErr.ExpireAt,
		},
	})
	c.Abort()
	logger.LogError(c.Request.Context(), common.LogText(
		"user %d | concurrency limit reached (limit=%d in_use=%d)",
		c.GetInt("id"),
		limitErr.Limit,
		limitErr.InUse,
	))
}
