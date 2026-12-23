package http

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
)

type (
	clientKey       struct{}
	trustedProxyKey struct{}
)

func withClient(logger *slog.Logger, proxies []netip.Prefix, hops int, h http.Handler) http.Handler {
	var warned atomic.Bool
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		addr, bad, err := clientAddr(r, proxies, hops)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if bad != "" && !warned.Swap(true) {
			logger.WarnContext(r.Context(), "unreadable X-Forwarded-For from a trusted proxy; requests through it share the proxy's rate limits",
				"entry", bad, "proxy", r.RemoteAddr)
		}
		ctx := context.WithValue(r.Context(), clientKey{}, addr)
		if peer, err := netip.ParseAddrPort(r.RemoteAddr); err == nil && trusted(peer.Addr().Unmap(), proxies) {
			ctx = context.WithValue(ctx, trustedProxyKey{}, true)
		}
		h.ServeHTTP(w, r.WithContext(ctx))
	})
}

func clientFromContext(ctx context.Context) netip.Addr {
	addr, _ := ctx.Value(clientKey{}).(netip.Addr)
	return addr
}

func ClientKey(r *http.Request) string {
	return rateLimitKey(clientFromContext(r.Context()))
}

// clientAddr returns the address of the client that sent r. That is the
// connection's peer unless the peer is a trusted proxy; then it is the
// nearest address in X-Forwarded-For that isn't one. Each proxy appends
// the address it received from, so the header is read from the right, and
// what lies left of the first untrusted address, which the client could
// have written, is ignored. After maxHops entries, if above 0, the walk
// stops at the last one read, trusted or not. An entry that can't be
// read stops the walk, and is returned as bad.
func clientAddr(r *http.Request, proxies []netip.Prefix, maxHops int) (addr netip.Addr, bad string, err error) {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}, "", fmt.Errorf("parse remote address %q: %w", r.RemoteAddr, err)
	}
	addr = peer.Addr().Unmap().WithZone("")
	if !trusted(addr, proxies) {
		return addr, "", nil
	}

	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i, hop := range slices.Backward(hops) {
		next, ok := parseHop(hop)
		if !ok {
			if hop = strings.TrimSpace(hop); hop == "" && len(hops) == 1 {
				return addr, "", nil // no header at all
			}
			return addr, hop, nil
		}
		addr = next
		if !trusted(addr, proxies) || (maxHops > 0 && len(hops)-i >= maxHops) {
			return addr, "", nil
		}
	}
	return addr, "", nil
}

func parseHop(s string) (netip.Addr, bool) {
	s = strings.Trim(strings.TrimSpace(s), `"`)
	addr, err := netip.ParseAddr(s)
	if err != nil {
		ap, err := netip.ParseAddrPort(s)
		if err != nil {
			if addr, err = netip.ParseAddr(strings.TrimSuffix(strings.TrimPrefix(s, "["), "]")); err != nil {
				return netip.Addr{}, false
			}
		} else {
			addr = ap.Addr()
		}
	}
	return addr.Unmap().WithZone(""), true
}

func trusted(addr netip.Addr, proxies []netip.Prefix) bool {
	for _, p := range proxies {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// An
// IPv6 client typically holds a whole /64, so all of it shares one limit.
// The loopback address stays itself: it is one machine, and a session
// shows this key as where it began, where ::/64 would say nothing.
func rateLimitKey(addr netip.Addr) string {
	if addr.Is6() && !addr.IsLoopback() {
		p, _ := addr.Prefix(64)
		return p.String()
	}
	return addr.String()
}

func viaTrustedProxy(ctx context.Context) bool {
	trusted, _ := ctx.Value(trustedProxyKey{}).(bool)
	return trusted
}
