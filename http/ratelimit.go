package http

import (
	"fmt"
	"log/slog"
	"net/http"

	"github.com/deploykitdev/deploykit"
)

func limitRequests(logger *slog.Logger, limiter deploykit.RateLimiter, name string, limit deploykit.Limit, h http.Handler) http.Handler {
	return limitByKey(logger, limiter, limit, func(r *http.Request) string {
		return name + ":" + ClientKey(r)
	}, h)
}

func limitByKey(logger *slog.Logger, limiter deploykit.RateLimiter, limit deploykit.Limit, key func(*http.Request) string, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok, retryAfter, err := limiter.Allow(r.Context(), key(r), limit)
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
