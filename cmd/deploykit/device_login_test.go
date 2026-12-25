package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	dkhttp "github.com/deploykitdev/deploykit/http"
)

func TestDeviceLogin(t *testing.T) {
	t.Parallel()

	url, dataDir := startServer(t)
	mustCreateUserWithPassword(t, dataDir, "jo@example.com", password)
	jo := mustLogIn(t, url, "jo@example.com", password)

	t.Run("OK", func(t *testing.T) {
		started := mustStartDeviceLogin(t, url)
		if started.Lifetime != 10*time.Minute || started.PollInterval != 5*time.Second || !strings.HasPrefix(started.Secret, "dkd_") {
			t.Fatalf("started=%+v", started)
		}
		if got := mustCollect(t, url, started); !got.Pending() {
			t.Fatalf("collected=%+v before approval, want pending", got)
		}

		var login map[string]any
		mustDecode(t, mustDo(t, jo, http.MethodPost, url+"/api/device-logins/lookup", codeBody(started)), &login)
		if login["name"] != "laptop" || login["client"] != "127.0.0.1" {
			t.Fatalf("login=%v", login)
		}
		mustStatus(t, mustDo(t, jo, http.MethodPost, url+"/api/device-logins/approve", codeBody(started)), http.StatusNoContent)

		got := mustCollect(t, url, started)
		if got.Pending() || got.Token.Name != "laptop" {
			t.Fatalf("collected=%+v, want approved", got)
		}
		mustStatus(t, mustDoBearer(t, got.Secret, http.MethodGet, url+"/api/user", ""), http.StatusOK)
		mustNotCollect(t, url, started)
	})

	t.Run("ErrRefused", func(t *testing.T) {
		started := mustStartDeviceLogin(t, url)
		mustStatus(t, mustDo(t, jo, http.MethodPost, url+"/api/device-logins/refuse", codeBody(started)), http.StatusNoContent)
		mustNotCollect(t, url, started)
	})

	t.Run("ErrApproveUnconfirmed", func(t *testing.T) {
		started := mustStartDeviceLogin(t, url)
		mustUnconfirmSessions(t, dataDir)
		mustUnconfirmedError(t, mustDo(t, jo, http.MethodPost, url+"/api/device-logins/approve", codeBody(started)))
		if got := mustCollect(t, url, started); !got.Pending() {
			t.Fatalf("collected=%+v, want pending", got)
		}
		mustConfirm(t, jo, url, password)
	})

	t.Run("ErrInvalidName", func(t *testing.T) {
		e := mustError(t, mustDo(t, http.DefaultClient, http.MethodPost, url+"/api/device-logins", `{"name":"a\u001b[2J"}`), http.StatusBadRequest, "Check the fields below.")
		mustFieldErrors(t, e, map[string][]string{"name": {"invalid"}})
	})
}

func TestDeviceLogin_ErrTooManyGuesses(t *testing.T) {
	t.Parallel()

	url, dataDir := startServer(t)
	mustCreateUserWithPassword(t, dataDir, "jo@example.com", password)
	mustCreateUserWithPassword(t, dataDir, "ana@example.com", password)
	jo := mustLogIn(t, url, "jo@example.com", password)
	started := mustStartDeviceLogin(t, url)

	for i := range 10 {
		path := []string{"lookup", "approve", "refuse"}[i%3]
		mustError(t, mustDo(t, jo, http.MethodPost, url+"/api/device-logins/"+path, `{"code":"BBBB-BBBB"}`), http.StatusNotFound, "That code isn't right, has expired or was already used.")
	}
	resp := mustDo(t, jo, http.MethodPost, url+"/api/device-logins/lookup", codeBody(started))
	mustStatus(t, resp, http.StatusTooManyRequests)
	if resp.Header.Get("Retry-After") == "" {
		t.Fatal("no Retry-After")
	}
	ana := mustLogIn(t, url, "ana@example.com", password)
	mustStatus(t, mustDo(t, ana, http.MethodPost, url+"/api/device-logins/lookup", codeBody(started)), http.StatusOK)
}

func TestDeviceLogin_ErrTooManyStarts(t *testing.T) {
	t.Parallel()

	url, _ := startServer(t)
	for range 5 {
		mustStartDeviceLogin(t, url)
	}
	mustStatus(t, mustDo(t, http.DefaultClient, http.MethodPost, url+"/api/device-logins", `{"name":"laptop"}`), http.StatusTooManyRequests)
}

func TestCurrentAccessTokenDelete(t *testing.T) {
	t.Parallel()

	url, dataDir := startServer(t)
	mustCreateUserWithPassword(t, dataDir, "jo@example.com", password)
	jo := mustLogIn(t, url, "jo@example.com", password)
	ended, kept := mustCreateAccessToken(t, jo, url), mustCreateAccessToken(t, jo, url)

	mustError(t, mustDo(t, jo, http.MethodDelete, url+"/api/token", ""), http.StatusBadRequest, "This request has no access token to delete.")
	mustStatus(t, mustDoBearer(t, ended.Secret, http.MethodDelete, url+"/api/token", ""), http.StatusNoContent)
	mustStatus(t, mustDoBearer(t, ended.Secret, http.MethodGet, url+"/api/user", ""), http.StatusUnauthorized)
	mustStatus(t, mustDoBearer(t, kept.Secret, http.MethodGet, url+"/api/user", ""), http.StatusOK)
}

const hung = 10 * time.Minute

func codeBody(l dkhttp.StartedDeviceLogin) string { return fmt.Sprintf(`{"code":%q}`, l.Code) }

func mustStartDeviceLogin(tb testing.TB, url string) dkhttp.StartedDeviceLogin {
	tb.Helper()
	ctx, cancel := context.WithTimeout(tb.Context(), hung)
	defer cancel()
	started, err := dkhttp.NewClient(url, "").StartDeviceLogin(ctx, "laptop")
	if err != nil {
		tb.Fatal(err)
	}
	return started
}

func mustCollect(tb testing.TB, url string, started dkhttp.StartedDeviceLogin) deploykit.DeviceLoginResult {
	tb.Helper()
	ctx, cancel := context.WithTimeout(tb.Context(), hung)
	defer cancel()
	result, err := dkhttp.NewClient(url, "").CollectDeviceLogin(ctx, started.Secret)
	if err != nil {
		tb.Fatal(err)
	}
	return result
}

func mustNotCollect(tb testing.TB, url string, started dkhttp.StartedDeviceLogin) {
	tb.Helper()
	ctx, cancel := context.WithTimeout(tb.Context(), hung)
	defer cancel()
	if _, err := dkhttp.NewClient(url, "").CollectDeviceLogin(ctx, started.Secret); dkhttp.APIErrorCode(err) != deploykit.ENOTFOUND {
		tb.Fatalf("err=%v, want %s", err, deploykit.ENOTFOUND)
	}
}

func mustStatus(tb testing.TB, resp *http.Response, want int) {
	tb.Helper()
	if resp.StatusCode != want {
		tb.Fatalf("%s %s: status=%d, want %d: %s", resp.Request.Method, resp.Request.URL.Path, resp.StatusCode, want, mustBody(tb, resp))
	}
}
