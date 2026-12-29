package http

import (
	"crypto/tls"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestRequestOrigin(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, host, origin, proto string
		tls, viaProxy             bool
		want                      string
	}{
		{name: "Origin", host: "10.0.0.5:8080", origin: "https://deploykit.example.com", want: "https://deploykit.example.com"},
		{name: "Host", host: "10.0.0.5:8080", want: "http://10.0.0.5:8080"},
		{name: "TLS", host: "deploykit.example.com", tls: true, want: "https://deploykit.example.com"},
		{name: "TrustedProto", host: "deploykit.example.com", proto: "https", viaProxy: true, want: "https://deploykit.example.com"},
		{name: "UntrustedProto", host: "deploykit.example.com", proto: "https", want: "http://deploykit.example.com"},
		{name: "OriginNull", host: "[2001:db8::1]:8080", origin: "null", want: "http://[2001:db8::1]:8080"},
		{name: "OriginShell", host: "10.0.0.5", origin: "https://x'$(id)", want: "http://10.0.0.5"},
		{name: "HostShell", host: "x';id;'", want: ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/api/organizations", nil)
			r.Host = tt.host
			if tt.origin != "" {
				r.Header.Set("Origin", tt.origin)
			}
			if tt.proto != "" {
				r.Header.Set("X-Forwarded-Proto", tt.proto)
			}
			if !tt.tls {
				r.TLS = nil
			} else {
				r.TLS = &tls.ConnectionState{}
			}
			if tt.viaProxy {
				r.RemoteAddr = "10.0.0.9:4000"
			}
			var got string
			withClient(slog.New(slog.DiscardHandler), []netip.Prefix{netip.MustParsePrefix("10.0.0.9/32")}, 1, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got = requestOrigin(r)
			})).ServeHTTP(httptest.NewRecorder(), r)
			if got != tt.want {
				t.Fatalf("requestOrigin=%q, want %q", got, tt.want)
			}
		})
	}
}
