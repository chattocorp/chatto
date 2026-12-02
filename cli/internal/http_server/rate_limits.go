package http_server

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/charmbracelet/log"
	"github.com/gin-gonic/gin"

	"github.com/chattocorp/chatto/cli/internal/core"
)

// rateLimitedMessage is the response text of every rate-limit denial on the
// authentication routes. It is the same for every route and every key, so a
// denial does not show whether an account exists.
const rateLimitedMessage = "Too many attempts. Please try again later."

// limitAuthRequests uses one unit of the authentication allowance of the
// client network (ADR-131, FDR-023). The client address comes from Gin's
// trusted-proxy resolution. The allowance is process-local, so the address
// stays in memory.
func (s *HTTPServer) limitAuthRequests(c *gin.Context) {
	err := s.core.AllowAuthRequest(c.Request.Context(), c.ClientIP())
	if err == nil {
		c.Next()
		return
	}
	if !writeRateLimited(c, err) {
		log.Error("Failed to check authentication rate limit", "error", err)
		writeAuthenticationUnavailable(c)
	}
	c.Abort()
}

// writeRateLimited writes a 429 response with Retry-After when err is a
// rate-limit denial, and reports whether it did.
func writeRateLimited(c *gin.Context, err error) bool {
	var limited *core.RateLimitedError
	if !errors.As(err, &limited) {
		return false
	}
	c.Header("Retry-After", strconv.Itoa(retryAfterSeconds(limited.RetryAfter)))
	c.JSON(http.StatusTooManyRequests, gin.H{"error": rateLimitedMessage})
	return true
}

// retryAfterSeconds rounds a retry time up to whole seconds, at least 1.
func retryAfterSeconds(d time.Duration) int {
	return max(1, int(math.Ceil(d.Seconds())))
}
