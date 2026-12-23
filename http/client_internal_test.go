package http

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

// clientAddr decides who a rate limit applies to, and a forged header
// must not let a client pick its own address.
func TestClientAddr(t *testing.T) {
	t.Parallel()

	proxies := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("fd00::/8")}
	for _, tt := range []struct {
		name    string
		remote  string
		xff     []string
		proxies []netip.Prefix
		want    string
		bad     string
	}{
		{"NoProxy", "203.0.113.7:5000", nil, proxies, "203.0.113.7", ""},
		{"HeaderIgnoredWithoutProxies", "203.0.113.7:5000", []string{"198.51.100.1"}, nil, "203.0.113.7", ""},
		{"HeaderIgnoredFromUntrustedPeer", "203.0.113.7:5000", []string{"198.51.100.1"}, proxies, "203.0.113.7", ""},
		{"ThroughProxy", "10.0.0.2:5000", []string{"198.51.100.1"}, proxies, "198.51.100.1", ""},
		{"ThroughTwoProxies", "10.0.0.2:5000", []string{"198.51.100.1, 10.0.0.9"}, proxies, "198.51.100.1", ""},
		{"ForgedEntryIgnored", "10.0.0.2:5000", []string{"1.2.3.4, 198.51.100.1"}, proxies, "198.51.100.1", ""},
		{"SeveralHeaders", "10.0.0.2:5000", []string{"1.2.3.4", "198.51.100.1"}, proxies, "198.51.100.1", ""},
		{"ProxyWithoutHeader", "10.0.0.2:5000", nil, proxies, "10.0.0.2", ""},
		{"MalformedEntryStops", "10.0.0.2:5000", []string{"198.51.100.1, garbage"}, proxies, "10.0.0.2", "garbage"},
		{"EmptyEntryStops", "10.0.0.2:5000", []string{"198.51.100.1,,10.0.0.9"}, proxies, "10.0.0.9", ""},
		{"AllProxies", "10.0.0.2:5000", []string{"10.0.0.8, 10.0.0.9"}, proxies, "10.0.0.8", ""},
		{"EntryWithPort", "10.0.0.2:5000", []string{"198.51.100.1:4711"}, proxies, "198.51.100.1", ""},
		{"IPv6EntryWithPort", "10.0.0.2:5000", []string{"[2001:db8::1]:443"}, proxies, "2001:db8::1", ""},
		{"IPv6EntryBracketed", "10.0.0.2:5000", []string{"[2001:db8::1]"}, proxies, "2001:db8::1", ""},
		{"QuotedEntry", "10.0.0.2:5000", []string{`"198.51.100.1"`}, proxies, "198.51.100.1", ""},
		{"IPv4MappedEntry", "10.0.0.2:5000", []string{"::ffff:198.51.100.1"}, proxies, "198.51.100.1", ""},
		{"ZonedPeerTrusted", "[fe80::1%en0]:5000", []string{"198.51.100.1"}, []netip.Prefix{netip.MustParsePrefix("fe80::/10")}, "198.51.100.1", ""},
		{"IPv4MappedPeer", "[::ffff:203.0.113.7]:5000", nil, proxies, "203.0.113.7", ""},
		{"IPv6ThroughProxy", "[fd00::1]:5000", []string{"2001:db8::1"}, proxies, "2001:db8::1", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/session", nil)
			r.RemoteAddr = tt.remote
			for _, v := range tt.xff {
				r.Header.Add("X-Forwarded-For", v)
			}
			got, bad, err := clientAddr(r, tt.proxies, 0)
			if err != nil {
				t.Fatal(err)
			}
			if got.String() != tt.want || bad != tt.bad {
				t.Fatalf("clientAddr=%s bad=%q, want %s bad=%q", got, bad, tt.want, tt.bad)
			}
		})
	}
}

// With one hop, as for the default private ranges, a trusted proxy's
// last entry is the client even when it is in a trusted range, so a
// client on the proxy's network can't slip a forged entry past it.
func TestClientAddr_OneHop(t *testing.T) {
	t.Parallel()

	proxies := []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16")}
	for _, tt := range []struct{ name, remote, xff, want string }{
		{"PrivateClient", "192.168.1.2:5000", "1.2.3.4, 192.168.1.50", "192.168.1.50"},
		{"PublicClient", "192.168.1.2:5000", "1.2.3.4, 198.51.100.1", "198.51.100.1"},
		{"NoHeader", "192.168.1.2:5000", "", "192.168.1.2"},
		{"UntrustedPeer", "203.0.113.7:5000", "1.2.3.4", "203.0.113.7"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/session", nil)
			r.RemoteAddr = tt.remote
			if tt.xff != "" {
				r.Header.Set("X-Forwarded-For", tt.xff)
			}
			got, _, err := clientAddr(r, proxies, 1)
			if err != nil {
				t.Fatal(err)
			}
			if got.String() != tt.want {
				t.Fatalf("clientAddr=%s, want %s", got, tt.want)
			}
		})
	}
}

func TestWithClient_WarnsOnce(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	h := withClient(slog.New(slog.NewTextHandler(&buf, nil)), []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, 0,
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for range 3 {
		r := httptest.NewRequest("POST", "/session", nil)
		r.RemoteAddr = "10.0.0.2:5000"
		r.Header.Set("X-Forwarded-For", "garbage")
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	if n := strings.Count(buf.String(), "unreadable X-Forwarded-For"); n != 1 {
		t.Fatalf("warned %d times, want once:\n%s", n, buf.String())
	}
}

func TestRateLimitKey(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ addr, want string }{
		{"203.0.113.7", "203.0.113.7"},
		{"2001:db8:1:2:3:4:5:6", "2001:db8:1:2::/64"},
		{"2001:db8:1:2:ffff::1", "2001:db8:1:2::/64"},
		{"127.0.0.1", "127.0.0.1"},
		{"::1", "::1"},
	} {
		if got := rateLimitKey(netip.MustParseAddr(tt.addr)); got != tt.want {
			t.Errorf("rateLimitKey(%s)=%s, want %s", tt.addr, got, tt.want)
		}
	}
}
