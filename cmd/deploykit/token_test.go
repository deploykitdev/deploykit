package main

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
)

func TestAccessTokenCreate(t *testing.T) {
	t.Parallel()

	url, dataDir := startServer(t)
	mustCreateUserWithPassword(t, dataDir, "jo@example.com", password)

	t.Run("OK", func(t *testing.T) {
		jo := mustLogIn(t, url, "jo@example.com", password)

		expires := time.Now().Add(90 * 24 * time.Hour).UTC().Truncate(time.Millisecond)
		body := fmt.Sprintf(`{"name":"CI","expiresAt":%q}`, expires.Format(time.RFC3339Nano))
		resp := mustDo(t, jo, http.MethodPost, url+"/api/tokens", body)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("status=%d, want %d: %s", resp.StatusCode, http.StatusCreated, mustBody(t, resp))
		}
		var created accessTokenCreated
		mustDecode(t, resp, &created)
		if created.Token.Name != "CI" || !created.Token.ExpiresAt.Equal(expires) || !strings.HasPrefix(created.Secret, "dkp_") || !strings.HasSuffix(created.Secret, created.Token.Hint) {
			t.Fatalf("created=%+v", created)
		}

		resp = mustDo(t, jo, http.MethodGet, url+"/api/tokens", "")
		list := mustBody(t, resp)
		if resp.StatusCode != http.StatusOK || !strings.Contains(list, created.Token.ID.String()) {
			t.Fatalf("status=%d list=%s, want the token", resp.StatusCode, list)
		}
		if strings.Contains(list, created.Secret[len("dkp_"):]) || strings.Contains(list, deploykit.HashToken(created.Secret)) {
			t.Fatal("the list holds the secret or its hash")
		}
	})

	t.Run("NeverExpires", func(t *testing.T) {
		jo := mustLogIn(t, url, "jo@example.com", password)

		resp := mustDo(t, jo, http.MethodPost, url+"/api/tokens", `{"name":"CI"}`)
		body := mustBody(t, resp)
		if resp.StatusCode != http.StatusCreated || strings.Contains(body, "expiresAt") || strings.Contains(body, "usedAt") {
			t.Fatalf("status=%d body=%s, want 201 without expiresAt or usedAt", resp.StatusCode, body)
		}
	})

	t.Run("ErrInvalid", func(t *testing.T) {
		jo := mustLogIn(t, url, "jo@example.com", password)

		resp := mustDo(t, jo, http.MethodPost, url+"/api/tokens", `{"name":"","expiresAt":"2020-01-01T00:00:00Z"}`)
		e := mustError(t, resp, http.StatusBadRequest, "Check the fields below.")
		mustFieldErrors(t, e, map[string][]string{"name": {"required"}, "expiresAt": {"invalid"}})
	})

	t.Run("ErrUnconfirmed", func(t *testing.T) {
		jo := mustLogIn(t, url, "jo@example.com", password)
		mustUnconfirmSessions(t, dataDir)

		mustUnconfirmedError(t, mustDo(t, jo, http.MethodPost, url+"/api/tokens", `{"name":"CI"}`))
		mustConfirm(t, jo, url, password)
		if resp := mustDo(t, jo, http.MethodPost, url+"/api/tokens", `{"name":"CI"}`); resp.StatusCode != http.StatusCreated {
			t.Fatalf("after confirming: status=%d, want %d: %s", resp.StatusCode, http.StatusCreated, mustBody(t, resp))
		}
	})
}

func TestAccessTokenDelete(t *testing.T) {
	t.Parallel()

	url, dataDir := startServer(t)
	mustCreateUserWithPassword(t, dataDir, "jo@example.com", password)
	mustCreateUserWithPassword(t, dataDir, "eve@example.com", password)
	jo := mustLogIn(t, url, "jo@example.com", password)
	eve := mustLogIn(t, url, "eve@example.com", password)
	token := mustCreateAccessToken(t, jo, url)

	t.Run("ErrOtherUsers", func(t *testing.T) {
		resp := mustDo(t, eve, http.MethodDelete, url+"/api/tokens/"+token.Token.ID.String(), "")
		mustError(t, resp, http.StatusNotFound, "Token not found.")
		if resp := mustDoBearer(t, token.Secret, http.MethodGet, url+"/api/user", ""); resp.StatusCode != http.StatusOK {
			t.Fatalf("status=%d after another user's delete, want %d", resp.StatusCode, http.StatusOK)
		}
	})

	t.Run("OK", func(t *testing.T) {
		resp := mustDo(t, jo, http.MethodDelete, url+"/api/tokens/"+token.Token.ID.String(), "")
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("status=%d, want %d: %s", resp.StatusCode, http.StatusNoContent, mustBody(t, resp))
		}
		resp = mustDoBearer(t, token.Secret, http.MethodGet, url+"/api/user", "")
		mustError(t, resp, http.StatusUnauthorized, "Invalid or expired access token.")
	})
}

func TestAccessTokenAuth(t *testing.T) {
	t.Parallel()

	o := startOrganization(t)
	jo := mustLogIn(t, o.url, "jo@example.com", password)
	token := mustCreateAccessToken(t, jo, o.url)
	base := o.url + "/api/organizations/" + o.org.ID.String()

	t.Run("ActsAsItsUser", func(t *testing.T) {
		var user deploykit.User
		mustDecode(t, mustDoBearer(t, token.Secret, http.MethodGet, o.url+"/api/user", ""), &user)
		if user.Email != "jo@example.com" {
			t.Fatalf("user=%+v, want Jo", user)
		}
		if resp := mustDoBearer(t, token.Secret, http.MethodGet, base+"/members", ""); resp.StatusCode != http.StatusOK {
			t.Fatalf("members: status=%d, want %d: %s", resp.StatusCode, http.StatusOK, mustBody(t, resp))
		}
	})

	// A program sends no Origin, so cross-origin protection lets its
	// writes through.
	t.Run("Writes", func(t *testing.T) {
		resp := mustDoBearer(t, token.Secret, http.MethodPost, o.url+"/api/organizations", `{"name":"From CI"}`)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("status=%d, want %d: %s", resp.StatusCode, http.StatusCreated, mustBody(t, resp))
		}
	})

	t.Run("ErrOtherOrganization", func(t *testing.T) {
		other := o.url + "/api/organizations/" + o.outsider.OrganizationID.String() + "/members"
		mustError(t, mustDoBearer(t, token.Secret, http.MethodGet, other, ""), http.StatusNotFound, "Organization not found.")
	})

	t.Run("RecordsUse", func(t *testing.T) {
		var list struct {
			Tokens []*deploykit.AccessToken `json:"tokens"`
		}
		mustDecode(t, mustDo(t, jo, http.MethodGet, o.url+"/api/tokens", ""), &list)
		if len(list.Tokens) != 1 || list.Tokens[0].UsedAt.IsZero() {
			t.Fatalf("tokens=%+v, want one with its use recorded", list.Tokens)
		}
	})

	t.Run("ErrIdentityRoutes", func(t *testing.T) {
		for _, route := range []struct{ method, path, body string }{
			{http.MethodGet, "/api/session", ""},
			{http.MethodDelete, "/api/session", ""},
			{http.MethodGet, "/api/sessions", ""},
			{http.MethodDelete, "/api/sessions", ""},
			{http.MethodDelete, "/api/sessions/sess_01m9v8b92xe71atb8rm422yxhq", ""},
			{http.MethodGet, "/api/tokens", ""},
			{http.MethodPost, "/api/session/confirm", fmt.Sprintf(`{"password":%q}`, password)},
			{http.MethodPost, "/api/tokens", `{"name":"Another"}`},
			{http.MethodDelete, "/api/tokens/" + token.Token.ID.String(), ""},
			{http.MethodPost, "/api/device-logins/lookup", `{"code":"BBBB-BBBB"}`},
			{http.MethodPost, "/api/device-logins/approve", `{"code":"BBBB-BBBB"}`},
			{http.MethodPost, "/api/device-logins/refuse", `{"code":"BBBB-BBBB"}`},
			{http.MethodPut, "/api/user/email", `{"email":"eve@example.com"}`},
			{http.MethodPut, "/api/user/password", `{"password":"a new and longer passphrase"}`},
		} {
			resp := mustDoBearer(t, token.Secret, route.method, o.url+route.path, route.body)
			mustError(t, resp, http.StatusForbidden, "An access token can't do this. Log in to the dashboard instead.")
		}
		if resp := mustDoBearer(t, token.Secret, http.MethodGet, o.url+"/api/user", ""); resp.StatusCode != http.StatusOK {
			t.Fatalf("token stopped working: status=%d", resp.StatusCode)
		}
	})

	t.Run("ErrInvalidBesideCookie", func(t *testing.T) {
		for _, auth := range []string{
			"Bearer " + deploykit.HashToken(token.Secret),
			"Bearer dkp_" + strings.Repeat("A", 26),
			"Bearer " + strings.Repeat("a", 4096),
			"Bearer",
		} {
			resp := mustDoAuth(t, jo, auth, http.MethodGet, o.url+"/api/user", "")
			if got := resp.Header.Get("WWW-Authenticate"); !strings.HasPrefix(got, "Bearer") {
				t.Errorf("%.20q: WWW-Authenticate=%q, want Bearer", auth, got)
			}
			mustError(t, resp, http.StatusUnauthorized, "Invalid or expired access token.")
		}
	})

	// A reverse proxy's Basic auth reaches deploykit on every request
	// from the dashboard.
	t.Run("OtherSchemesUseCookie", func(t *testing.T) {
		for _, auth := range []string{"Basic dXNlcjpwYXNz", token.Secret} {
			if resp := mustDoAuth(t, jo, auth, http.MethodGet, o.url+"/api/session", ""); resp.StatusCode != http.StatusOK {
				t.Fatalf("%.20q: status=%d, want %d: %s", auth, resp.StatusCode, http.StatusOK, mustBody(t, resp))
			}
			resp := mustDoAuth(t, http.DefaultClient, auth, http.MethodGet, o.url+"/api/user", "")
			mustError(t, resp, http.StatusUnauthorized, "You must be logged in.")
		}
	})

	t.Run("SchemeAnyCase", func(t *testing.T) {
		resp := mustDoAuth(t, http.DefaultClient, "bearer "+token.Secret, http.MethodGet, o.url+"/api/user", "")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status=%d, want %d: %s", resp.StatusCode, http.StatusOK, mustBody(t, resp))
		}
	})
}

type accessTokenCreated struct {
	Token  deploykit.AccessToken `json:"token"`
	Secret string                `json:"secret"`
}

func mustCreateAccessToken(tb testing.TB, client *http.Client, url string) accessTokenCreated {
	tb.Helper()
	resp := mustDo(tb, client, http.MethodPost, url+"/api/tokens", `{"name":"CI"}`)
	if resp.StatusCode != http.StatusCreated {
		tb.Fatalf("create token: status=%d: %s", resp.StatusCode, mustBody(tb, resp))
	}
	var created accessTokenCreated
	mustDecode(tb, resp, &created)
	return created
}

func mustDoBearer(tb testing.TB, secret, method, url, body string) *http.Response {
	tb.Helper()
	return mustDoAuth(tb, http.DefaultClient, "Bearer "+secret, method, url, body)
}

func mustDoAuth(tb testing.TB, client *http.Client, auth, method, url, body string) *http.Response {
	tb.Helper()
	req, err := http.NewRequest(method, url, bytes.NewBufferString(body))
	if err != nil {
		tb.Fatal(err)
	}
	req.Header.Set("Authorization", auth)
	resp, err := client.Do(req)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { resp.Body.Close() })
	return resp
}
