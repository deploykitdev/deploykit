package http

import (
	"fmt"
	"log/slog"
	"net/http"

	"github.com/deploykitdev/deploykit"
)

// limitRequests refuses a request over limit for its client's address
// with ETOOMANYREQUESTS.
func limitRequests(logger *slog.Logger, limiter deploykit.RateLimiter, name string, limit deploykit.Limit, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := name + ":" + rateLimitKey(clientFromContext(r.Context()))
		ok, retryAfter, err := limiter.Allow(r.Context(), key, limit)
		if err != nil {
			writeError(w, r, logger, fmt.Errorf("rate limit: %w", err))
			return
		}
		if !ok {
			writeError(w, r, logger, deploykit.TooManyRequests(retryAfter))
			return
		}
		h.ServeHTTP(w, r)
	})
}
