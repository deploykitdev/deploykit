package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/ui"
)

func TestRoutes(t *testing.T) {
	t.Parallel()

	url, _ := startServer(t)

	t.Run("Healthz", func(t *testing.T) {
		resp, err := http.Get(url + "/healthz")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if got, want := resp.StatusCode, http.StatusOK; got != want {
			t.Fatalf("status=%d, want %d", got, want)
		}
	})

	t.Run("NotFound", func(t *testing.T) {
		resp, err := http.Get(url + "/api/nope")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if got, want := resp.StatusCode, http.StatusNotFound; got != want {
			t.Fatalf("status=%d, want %d", got, want)
		}

		e := mustError(t, resp, http.StatusNotFound, "Not found.")
		if e.Code != deploykit.ENOTFOUND || e.Params != nil || e.Fields != nil {
			t.Fatalf("error=%+v, want only code %q and the message", e, deploykit.ENOTFOUND)
		}
	})

	t.Run("UI", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodGet, url+"/servers/srv_123", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Cookie", "__Host-deploykit_session=dks_stale")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		want := http.StatusOK
		if ui.Dist() == nil {
			want = http.StatusServiceUnavailable
		}
		if resp.StatusCode != want {
			t.Fatalf("status=%d, want %d", resp.StatusCode, want)
		}
		if got := resp.Header.Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
			t.Fatalf("Content-Type=%q, want text/html", got)
		}
		if resp.Header.Get("Content-Security-Policy") == "" {
			t.Fatal("no Content-Security-Policy")
		}
		if got := resp.Header.Get("Set-Cookie"); got != "" {
			t.Fatalf("Set-Cookie=%q on a dashboard page, want none", got)
		}
	})

	t.Run("ErrNotLoggedIn", func(t *testing.T) {
		for _, route := range []struct{ method, path string }{
			{http.MethodGet, "/api/session"},
			{http.MethodDelete, "/api/session"},
			{http.MethodPost, "/api/session/confirm"},
			{http.MethodGet, "/api/sessions"},
			{http.MethodDelete, "/api/sessions"},
			{http.MethodDelete, "/api/sessions/sess_01m9v8b92xe71atb8rm422yxhq"},
			{http.MethodGet, "/api/tokens"},
			{http.MethodPost, "/api/tokens"},
			{http.MethodDelete, "/api/tokens/tok_01m9v8b92xe71atb8rm422yxhq"},
			{http.MethodDelete, "/api/token"},
			{http.MethodPost, "/api/device-logins/lookup"},
			{http.MethodPost, "/api/device-logins/approve"},
			{http.MethodPost, "/api/device-logins/refuse"},
			{http.MethodGet, "/api/user"},
			{http.MethodPatch, "/api/user"},
			{http.MethodPut, "/api/user/email"},
			{http.MethodPut, "/api/user/password"},
			{http.MethodPut, "/api/user/avatar"},
			{http.MethodDelete, "/api/user/avatar"},
			{http.MethodGet, "/api/organizations"},
			{http.MethodPost, "/api/organizations"},
			{http.MethodGet, "/api/providers"},
			{http.MethodGet, "/api/agent"},
		} {
			t.Run(route.method+" "+route.path, func(t *testing.T) {
				mustError(t, mustDo(t, newClient(t), route.method, url+route.path, ""), http.StatusUnauthorized, "You must be logged in.")
			})
		}
	})

	const login = `{"email":"jo@example.com","password":"correct horse battery staple"}`
	const signup = `{"name":"Jo","email":"jo@example.com","password":"correct horse battery staple"}`

	t.Run("ErrInvalidBody", func(t *testing.T) {
		tooLong := strings.Repeat("a", 20<<10)
		for _, path := range []string{"/api/session", "/api/users"} {
			for _, body := range []string{`{"email":`, strings.Replace(signup, "Jo", tooLong, 1), strings.Replace(login, "jo", tooLong, 1)} {
				resp := mustDo(t, newClient(t), http.MethodPost, url+path, body)
				mustError(t, resp, http.StatusBadRequest, "Invalid JSON body.")
			}
		}
	})

	t.Run("ErrCrossOrigin", func(t *testing.T) {
		for path, body := range map[string]string{"/api/session": login, "/api/users": signup} {
			req, err := http.NewRequest(http.MethodPost, url+path, strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Sec-Fetch-Site", "cross-site")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			if findCookie(resp, sessionCookie) != nil {
				t.Fatalf("%s: a cross-site request set a session cookie", path)
			}
			mustError(t, resp, http.StatusForbidden, "Cross-origin request refused.")
		}
		mustSignupState(t, url, deploykit.SignupState{Open: true, FirstUser: true})
	})
}
