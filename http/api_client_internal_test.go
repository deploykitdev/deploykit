package http

import (
	"errors"
	"net"
	"net/url"
	"os"
	"syscall"
	"testing"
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
