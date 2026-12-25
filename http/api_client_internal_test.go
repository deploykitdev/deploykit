package http

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

func TestUnreachableError(t *testing.T) {
	t.Parallel()

	for want, err := range map[string]error{
		"can't reach http://home.lan (there is no such address)": &net.OpError{Err: &net.DNSError{IsNotFound: true}},
		"can't reach http://home.lan (connection refused)":       &net.OpError{Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)},
		"can't reach http://home.lan (it didn't answer in time)": &url.Error{Err: os.ErrDeadlineExceeded},
		"can't reach http://home.lan (network is unreachable)":   syscall.ENETUNREACH,
	} {
		if got := (&UnreachableError{URL: "http://home.lan", Err: err}).Error(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestClient_checkPlainHTTP(t *testing.T) {
	t.Parallel()

	for address, private := range map[string]bool{
		"127.0.0.1:80":            true,
		"[::1]:80":                true,
		"10.1.2.3:80":             true,
		"192.168.1.5:8080":        true,
		"172.31.0.1:80":           true,
		"100.101.102.103:80":      true,
		"[fd7a:115c:a1e0::1]:80":  true,
		"169.254.1.1:80":          true,
		"[fe80::1%en0]:80":        true,
		"[::ffff:192.168.1.5]:80": true,
		"203.0.113.9:80":          false,
		"100.128.0.1:80":          false,
		"172.32.0.1:80":           false,
		"[2001:db8::1]:80":        false,
		"[::ffff:8.8.8.8]:80":     false,
	} {
		err := (&Client{}).checkPlainHTTP("tcp", address, nil)
		if private != (err == nil) || (!private && !errors.As(err, &PublicHTTPError{})) {
			t.Errorf("%s: err=%v, want allowed=%v", address, err, private)
		}
		if err := (&Client{AllowPublicHTTP: true}).checkPlainHTTP("tcp", address, nil); err != nil {
			t.Errorf("%s: refused though public HTTP is allowed: %v", address, err)
		}
	}
}

type neverAnswers struct{}

func (neverAnswers) RoundTrip(r *http.Request) (*http.Response, error) {
	<-r.Context().Done()
	return nil, r.Context().Err()
}

func TestClient_GivesUp(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name        string
		callersTime time.Duration
		want        time.Duration
	}{
		{"AfterClientTimeout", 0, clientTimeout},
		{"AtCallersEarlierDeadline", time.Second, time.Second},
		{"AtCallersLaterDeadline", time.Hour, time.Hour},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				if tt.callersTime > 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, tt.callersTime)
					defer cancel()
				}
				c := NewClient("http://home.lan", "")
				c.client.Transport = neverAnswers{}
				started := time.Now()
				err := c.DeleteCurrentAccessToken(ctx)
				if !errors.As(err, new(*UnreachableError)) {
					t.Errorf("err=%v", err)
				}
				if took := time.Since(started); took != tt.want {
					t.Errorf("gave up after %s, want %s", took, tt.want)
				}
			})
		})
	}
}

func TestClient_ConnectsWithin(t *testing.T) {
	t.Parallel()

	inAnHour := time.Now().Add(time.Hour)
	limited, cancel := context.WithDeadline(t.Context(), inAnHour)
	defer cancel()
	for _, tt := range []struct {
		name         string
		ctx          context.Context
		wantTimeout  time.Duration
		wantDeadline time.Time
	}{
		{"ConnectTimeout", t.Context(), connectTimeout, time.Time{}},
		{"CallersDeadline", limited, 0, inAnHour},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := NewClient("http://home.lan", "")
			var dialer *net.Dialer
			c.client.Transport.(*http.Transport).DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
				dialer = c.plainHTTPDialer(ctx)
				return nil, syscall.ECONNREFUSED
			}
			if err := c.DeleteCurrentAccessToken(tt.ctx); !errors.Is(err, syscall.ECONNREFUSED) {
				t.Fatalf("err=%v", err)
			}
			if dialer.Timeout != tt.wantTimeout || !dialer.Deadline.Equal(tt.wantDeadline) {
				t.Errorf("timeout=%s deadline=%s, want %s and %s", dialer.Timeout, dialer.Deadline, tt.wantTimeout, tt.wantDeadline)
			}
		})
	}
}

func TestClient_ErrOnlyPlainHTTP(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := NewClient("https://home.lan", "")
		c.client.Transport.(*http.Transport).DialContext = func(context.Context, string, string) (net.Conn, error) {
			ours, plain := net.Pipe()
			go io.Copy(io.Discard, plain)
			go io.WriteString(plain, "HTTP/1.1 400 Bad Request\r\nConnection: close\r\n\r\n")
			return ours, nil
		}
		if err := c.DeleteCurrentAccessToken(t.Context()); err == nil || !strings.Contains(err.Error(), "write the address with http://") {
			t.Fatalf("err=%v", err)
		}
	})
}
