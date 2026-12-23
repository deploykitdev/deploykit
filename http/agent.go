package http

import (
	"log/slog"
	"net/http"
	"net/url"
	"strings"
)

type agentRelease struct {
	URL     string `json:"url"`
	Version string `json:"version"`
}

func handleAgentView(logger *slog.Logger, agent agentRelease) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := encode(w, r, http.StatusOK, agent); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func requestOrigin(r *http.Request) string {
	if o, err := url.Parse(r.Header.Get("Origin")); err == nil && (o.Scheme == "http" || o.Scheme == "https") && plainHost(o.Host) {
		return o.Scheme + "://" + o.Host
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if proto := r.Header.Get("X-Forwarded-Proto"); viaTrustedProxy(r.Context()) && (proto == "http" || proto == "https") {
		scheme = proto
	}
	if !plainHost(r.Host) {
		return ""
	}
	return scheme + "://" + r.Host
}

func plainHost(host string) bool {
	if host == "" {
		return false
	}
	for _, c := range host {
		if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789.-:[]", c) {
			return false
		}
	}
	return true
}
