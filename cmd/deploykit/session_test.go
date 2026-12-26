package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/argon2"
	"github.com/deploykitdev/deploykit/inmem"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/sqlite"
)

const sessionCookie = "__Host-deploykit_session"

func TestSessionCreate(t *testing.T) {
	t.Parallel()

	url, dataDir := startServer(t)
	mustCreateUserWithPassword(t, dataDir, "jo@example.com", "correct horse battery staple")

	t.Run("ErrWrongPassword", func(t *testing.T) {
		resp := mustDo(t, newClient(t), http.MethodPost, url+"/api/session", `{"email":"jo@example.com","password":"wrong horse battery staple"}`)
		mustError(t, resp, http.StatusUnauthorized, "Invalid email address or password.")
		if findCookie(resp, sessionCookie) != nil {
			t.Fatal("failed login set a session cookie")
		}
	})

	t.Run("OK", func(t *testing.T) {
		client := newClient(t)

		resp := mustDo(t, client, http.MethodPost, url+"/api/session", `{"email":"jo@example.com","password":"correct horse battery staple"}`)
		if got, want := resp.StatusCode, http.StatusCreated; got != want {
			t.Fatalf("status=%d, want %d", got, want)
		}
		cookie := findCookie(resp, sessionCookie)
		if cookie == nil {
			t.Fatal("no session cookie")
		}
		if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" {
			t.Fatalf("cookie=%+v, want Secure, HttpOnly, SameSite=Lax, Path=/", cookie)
		}
		var session deploykit.Session
		mustDecode(t, resp, &session)
		if session.User == nil || session.User.Email != "jo@example.com" {
			t.Fatalf("session=%+v, want jo@example.com's", session)
		}
		if strings.Contains(mustBody(t, mustDo(t, client, http.MethodGet, url+"/api/session", "")), cookie.Value) {
			t.Fatal("a response body holds the session token")
		}

		resp = mustDo(t, client, http.MethodGet, url+"/api/session", "")
		if got, want := resp.StatusCode, http.StatusOK; got != want {
			t.Fatalf("GET /session: status=%d, want %d", got, want)
		}
		var current deploykit.Session
		mustDecode(t, resp, &current)
		if current.ID != session.ID {
			t.Fatalf("current session=%s, want %s", current.ID, session.ID)
		}
	})
}

// With --insecure-http the cookie drops Secure, and with it the __Host-
// prefix, which browsers refuse without Secure.
func TestSessionCreate_InsecureHTTP(t *testing.T) {
	t.Parallel()

	url, dataDir := startServer(t, "--insecure-http")
	mustCreateUserWithPassword(t, dataDir, "jo@example.com", "correct horse battery staple")
	client := newClient(t)

	resp := mustDo(t, client, http.MethodPost, url+"/api/session", `{"email":"jo@example.com","password":"correct horse battery staple"}`)
	if got, want := resp.StatusCode, http.StatusCreated; got != want {
		t.Fatalf("status=%d, want %d", got, want)
	}
	cookie := findCookie(resp, "deploykit_session")
	if cookie == nil || cookie.Secure || !cookie.HttpOnly {
		t.Fatalf("cookie=%+v, want deploykit_session, HttpOnly, not Secure", cookie)
	}
	if findCookie(resp, sessionCookie) != nil {
		t.Fatalf("also set %s", sessionCookie)
	}

	resp = mustDo(t, client, http.MethodGet, url+"/api/session", "")
	if got, want := resp.StatusCode, http.StatusOK; got != want {
		t.Fatalf("GET /session: status=%d, want %d", got, want)
	}
}

func TestServe_ErrBoolEnv(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"DEPLOYKIT_INSECURE_HTTP", "DEPLOYKIT_UPGRADE_AGENTS", "DEPLOYKIT_ALLOW_SIGNUP", "DEPLOYKIT_PRIVATE_NETWORK"} {
		err := run(context.Background(), []string{"deploykit", "serve", "--data", t.TempDir()}, envOf(name, "maybe"), io.Discard, io.Discard)
		if got, want := fmt.Sprint(err), name+`="maybe": want true or false`; got != want {
			t.Fatalf("err=%q, want %q", got, want)
		}
	}
}

func TestSessionCreate_RateLimit(t *testing.T) {
	t.Parallel()

	const login = `{"email":%q,"password":"wrong horse battery staple"}`

	t.Run("PerAccount", func(t *testing.T) {
		t.Parallel()
		url, dataDir := startServer(t)
		mustCreateUserWithPassword(t, dataDir, "jo@example.com", "correct horse battery staple")
		client := newClient(t)
		for range 5 {
			mustDo(t, client, http.MethodPost, url+"/api/session", fmt.Sprintf(login, "jo@example.com"))
		}
		resp := mustDo(t, client, http.MethodPost, url+"/api/session", fmt.Sprintf(login, "jo@example.com"))
		if got, want := resp.Header.Get("Retry-After"), "60"; got != want {
			t.Fatalf("Retry-After=%q, want %q", got, want)
		}
		mustError(t, resp, http.StatusTooManyRequests, "Too many attempts. Try again in 60 seconds.")

		req, err := http.NewRequest(http.MethodPost, url+"/api/session", strings.NewReader(`{"email":"jo@example.com","password":"correct horse battery staple"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Forwarded-For", "198.51.100.9")
		resp, err = http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("from another client: status=%d, want %d", resp.StatusCode, http.StatusCreated)
		}
	})

	t.Run("PerClient", func(t *testing.T) {
		t.Parallel()
		url, dataDir := startServer(t)
		emails := mustCreateUsers(t, dataDir, 11)
		client := newClient(t)
		for _, email := range emails[:10] {
			resp := mustDo(t, client, http.MethodPost, url+"/api/session", fmt.Sprintf(login, email))
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("attempt for %s: status=%d, want %d", email, resp.StatusCode, http.StatusUnauthorized)
			}
		}
		resp := mustDo(t, client, http.MethodPost, url+"/api/session", fmt.Sprintf(login, emails[10]))
		if got, want := resp.Header.Get("Retry-After"), "6"; got != want {
			t.Fatalf("Retry-After=%q, want %q", got, want)
		}
		mustError(t, resp, http.StatusTooManyRequests, "Too many attempts. Try again in 6 seconds.")
	})

	t.Run("TrustedProxy", func(t *testing.T) {
		t.Parallel()
		url, dataDir := startServer(t, "--trusted-proxy", "127.0.0.1")
		emails := mustCreateUsers(t, dataDir, 12)
		attempt := func(email, client string) int { return attemptVia(t, url, fmt.Sprintf(login, email), client) }
		for _, email := range emails[:10] {
			attempt(email, "198.51.100.1")
		}
		if got := attempt(emails[10], "198.51.100.1"); got != http.StatusTooManyRequests {
			t.Fatalf("11th from 198.51.100.1: status=%d, want %d", got, http.StatusTooManyRequests)
		}
		if got := attempt(emails[11], "198.51.100.2"); got != http.StatusUnauthorized {
			t.Fatalf("first from 198.51.100.2: status=%d, want %d", got, http.StatusUnauthorized)
		}
	})

	// By default only the entry the proxy wrote is believed: a client on
	// the proxy's private network can't pass forged entries through it.
	t.Run("DefaultProxyOneHop", func(t *testing.T) {
		t.Parallel()
		url, dataDir := startServer(t)
		emails := mustCreateUsers(t, dataDir, 12)
		for i := range 10 {
			attemptVia(t, url, fmt.Sprintf(login, emails[i]), fmt.Sprintf("203.0.113.%d, 127.0.0.5", i))
		}
		if got := attemptVia(t, url, fmt.Sprintf(login, emails[10]), "203.0.113.10, 127.0.0.5"); got != http.StatusTooManyRequests {
			t.Fatalf("11th from 127.0.0.5 with forged entries: status=%d, want %d", got, http.StatusTooManyRequests)
		}
		if got := attemptVia(t, url, fmt.Sprintf(login, emails[11]), "198.51.100.7"); got != http.StatusUnauthorized {
			t.Fatalf("first from 198.51.100.7: status=%d, want %d", got, http.StatusUnauthorized)
		}
	})

	t.Run("TrustNone", func(t *testing.T) {
		t.Parallel()
		url, dataDir := startServer(t, "--trusted-proxy", "none")
		emails := mustCreateUsers(t, dataDir, 11)
		for i := range 10 {
			attemptVia(t, url, fmt.Sprintf(login, emails[i]), fmt.Sprintf("203.0.113.%d", i))
		}
		if got := attemptVia(t, url, fmt.Sprintf(login, emails[10]), "203.0.113.10"); got != http.StatusTooManyRequests {
			t.Fatalf("11th: status=%d, want %d", got, http.StatusTooManyRequests)
		}
	})
}

func attemptVia(tb testing.TB, url, body, xff string) int {
	tb.Helper()
	req, err := http.NewRequest(http.MethodPost, url+"/api/session", strings.NewReader(body))
	if err != nil {
		tb.Fatal(err)
	}
	req.Header.Set("X-Forwarded-For", xff)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		tb.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func TestServe_ErrTrustedProxy(t *testing.T) {
	t.Parallel()

	t.Run("Flag", func(t *testing.T) {
		t.Parallel()
		err := run(context.Background(), []string{"deploykit", "serve", "--data", t.TempDir(), "--trusted-proxy", "10.0.0.0/33"}, noEnv, io.Discard, io.Discard)
		if err == nil || !strings.Contains(err.Error(), `invalid CIDR "10.0.0.0/33"`) {
			t.Fatalf("err=%v, want invalid CIDR", err)
		}
	})

	t.Run("Env", func(t *testing.T) {
		t.Parallel()
		getenv := func(key string) string {
			if key == "DEPLOYKIT_TRUSTED_PROXIES" {
				return "10.0.0.1, proxy.local"
			}
			return ""
		}
		err := run(context.Background(), []string{"deploykit", "serve", "--data", t.TempDir()}, getenv, io.Discard, io.Discard)
		if got, want := fmt.Sprint(err), `DEPLOYKIT_TRUSTED_PROXIES: invalid address "proxy.local"`; got != want {
			t.Fatalf("err=%q, want %q", got, want)
		}
	})
}

func TestServe_ErrNetworkObserver(t *testing.T) {
	t.Parallel()

	for _, value := range []string{"", "51831", "deploykit.example.com", ":udp", ":70000"} {
		err := run(context.Background(), []string{"deploykit", "serve", "--data", t.TempDir(), "--network-observer", value}, noEnv, io.Discard, io.Discard)
		if err == nil || !strings.HasPrefix(err.Error(), "--network-observer: want a port") {
			t.Errorf("%q: err=%v", value, err)
		}
	}
	for _, value := range []string{"0.0.0.0:51831", "[::]:51831"} {
		err := run(context.Background(), []string{"deploykit", "serve", "--data", t.TempDir(), "--network-observer", value}, noEnv, io.Discard, io.Discard)
		if err == nil || !strings.HasPrefix(err.Error(), "--network-observer: servers can't reach deploykit at ") {
			t.Errorf("%q: err=%v", value, err)
		}
	}
}

func TestServe_RunsWhenAnotherProgramHasTheObserversPort(t *testing.T) {
	t.Parallel()

	taken, err := net.ListenUDP("udp", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	warned := make(chan struct{}, 1)
	startServerLogging(t, newDataDir(t), noEnv, func(line string) {
		if strings.Contains(line, "two servers behind different routers may not find each other") {
			warned <- struct{}{}
		}
	}, "--network-observer", fmt.Sprintf(":%d", taken.LocalAddr().(*net.UDPAddr).Port))
	<-warned
}

func TestSessionView_ErrUnknownToken(t *testing.T) {
	t.Parallel()

	url, _ := startServer(t)
	req, err := http.NewRequest(http.MethodGet, url+"/api/session", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: deploykit.NewSessionToken()})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if cookie := findCookie(resp, sessionCookie); cookie == nil || cookie.MaxAge >= 0 {
		t.Fatalf("cookie=%+v, want it cleared", cookie)
	}
	mustError(t, resp, http.StatusUnauthorized, "You must be logged in.")
}

func TestSessionConfirm(t *testing.T) {
	t.Parallel()

	const right, wrong = `{"password":"correct horse battery staple"}`, `{"password":"wrong horse battery staple"}`

	url, dataDir := startServer(t)
	mustCreateUserWithPassword(t, dataDir, "jo@example.com", "correct horse battery staple")

	t.Run("ErrWrongPassword", func(t *testing.T) {
		client := mustLogIn(t, url, "jo@example.com", "correct horse battery staple")
		mustUnconfirmSessions(t, dataDir)

		resp := mustDo(t, client, http.MethodPost, url+"/api/session/confirm", wrong)
		if got, want := resp.StatusCode, http.StatusBadRequest; got != want {
			t.Fatalf("status=%d, want %d", got, want)
		}
		want := `{"error":{"code":"invalid","message":"Check the fields below.",` +
			`"fields":{"password":[{"code":"invalid","message":"This isn't your current password."}]}}}` + "\n"
		if got := mustBody(t, resp); got != want {
			t.Fatalf("body=%s, want %s", got, want)
		}
		mustUnconfirmedError(t, mustDo(t, client, http.MethodPut, url+"/api/user/email", `{"email":"joanna@example.com"}`))
	})

	t.Run("OK", func(t *testing.T) {
		client := mustLogIn(t, url, "jo@example.com", "correct horse battery staple")
		mustUnconfirmSessions(t, dataDir)

		before := time.Now()
		resp := mustDo(t, client, http.MethodPost, url+"/api/session/confirm", right)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status=%d, want %d: %s", resp.StatusCode, http.StatusOK, mustBody(t, resp))
		}
		var session deploykit.Session
		mustDecode(t, resp, &session)
		if session.ConfirmedAt.Before(before.Add(-time.Second)) {
			t.Fatalf("confirmedAt=%v, want about now", session.ConfirmedAt)
		}
	})

	t.Run("ErrRateLimit", func(t *testing.T) {
		client := mustLogIn(t, url, "jo@example.com", "correct horse battery staple")

		for range 5 {
			mustDo(t, client, http.MethodPost, url+"/api/session/confirm", wrong)
		}
		resp := mustDo(t, client, http.MethodPost, url+"/api/session/confirm", right)
		if got, want := resp.Header.Get("Retry-After"), "60"; got != want {
			t.Fatalf("Retry-After=%q, want %q", got, want)
		}
		mustError(t, resp, http.StatusTooManyRequests, "Too many attempts. Try again in 60 seconds.")

		other := mustLogIn(t, url, "jo@example.com", "correct horse battery staple")
		mustConfirm(t, other, url, "correct horse battery staple")
	})
}

func TestSessionDelete(t *testing.T) {
	t.Parallel()

	url, dataDir := startServer(t)
	mustCreateUserWithPassword(t, dataDir, "jo@example.com", "correct horse battery staple")
	client := newClient(t)
	resp := mustDo(t, client, http.MethodPost, url+"/api/session", `{"email":"jo@example.com","password":"correct horse battery staple"}`)
	token := findCookie(resp, sessionCookie).Value
	resp.Body.Close()

	resp = mustDo(t, client, http.MethodDelete, url+"/api/session", "")
	resp.Body.Close()
	if got, want := resp.StatusCode, http.StatusNoContent; got != want {
		t.Fatalf("status=%d, want %d", got, want)
	}
	if cookie := findCookie(resp, sessionCookie); cookie == nil || cookie.MaxAge >= 0 {
		t.Fatalf("cookie=%+v, want it cleared", cookie)
	}

	req, err := http.NewRequest(http.MethodGet, url+"/api/session", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	mustError(t, resp, http.StatusUnauthorized, "You must be logged in.")
}

func TestSessionIndex(t *testing.T) {
	t.Parallel()

	url, dataDir := startServer(t)
	mustCreateUserWithPassword(t, dataDir, "jo@example.com", "correct horse battery staple")
	laptop, phone := newClient(t), newClient(t)
	first := mustLogInWith(t, laptop, url, "jo@example.com", "Firefox")
	second := mustLogInWith(t, phone, url, "jo@example.com", "Safari")

	resp := mustDo(t, laptop, http.MethodGet, url+"/api/sessions", "")
	if got, want := resp.StatusCode, http.StatusOK; got != want {
		t.Fatalf("status=%d, want %d", got, want)
	}
	body := mustBody(t, resp)
	var list struct {
		Sessions []*deploykit.Session `json:"sessions"`
		N        int                  `json:"n"`
	}
	if err := json.Unmarshal([]byte(body), &list); err != nil {
		t.Fatal(err)
	}
	if list.N != 2 || len(list.Sessions) != 2 {
		t.Fatalf("n=%d sessions=%d, want 2 and 2", list.N, len(list.Sessions))
	}
	for i, want := range []struct {
		session   *deploykit.Session
		userAgent string
	}{{second.session, "Safari"}, {first.session, "Firefox"}} {
		got := list.Sessions[i]
		if got.ID != want.session.ID || got.UserAgent != want.userAgent || got.Client == "" || got.ActiveAt.IsZero() {
			t.Fatalf("session %d=%+v, want %s from %s with a client and its last use", i, got, want.session.ID, want.userAgent)
		}
	}
	for _, secret := range []string{first.token, second.token, deploykit.HashToken(first.token), deploykit.HashToken(second.token)} {
		if strings.Contains(body, secret) {
			t.Fatal("the list holds a session token or its hash")
		}
	}
	if strings.Contains(body, `"user":`) {
		t.Fatalf("body=%s, want no user attached", body)
	}
}

func TestSessionRevoke(t *testing.T) {
	t.Parallel()

	url, dataDir := startServer(t)
	mustCreateUserWithPassword(t, dataDir, "jo@example.com", "correct horse battery staple")
	mustCreateUserWithPassword(t, dataDir, "ana@example.com", "correct horse battery staple")

	t.Run("OK", func(t *testing.T) {
		laptop, phone := newClient(t), newClient(t)
		mustLogInWith(t, laptop, url, "jo@example.com", "Firefox")
		other := mustLogInWith(t, phone, url, "jo@example.com", "Safari")

		resp := mustDo(t, laptop, http.MethodDelete, url+"/api/sessions/"+other.session.ID.String(), "")
		if got, want := resp.StatusCode, http.StatusNoContent; got != want {
			t.Fatalf("status=%d, want %d", got, want)
		}
		if findCookie(resp, sessionCookie) != nil {
			t.Fatal("logging another device out set this one's cookie")
		}
		mustError(t, mustDo(t, phone, http.MethodGet, url+"/api/session", ""), http.StatusUnauthorized, "You must be logged in.")
		if got := mustDo(t, laptop, http.MethodGet, url+"/api/session", "").StatusCode; got != http.StatusOK {
			t.Fatalf("this session: status=%d, want %d", got, http.StatusOK)
		}
	})

	t.Run("Own", func(t *testing.T) {
		client := newClient(t)
		own := mustLogInWith(t, client, url, "jo@example.com", "Firefox")

		resp := mustDo(t, client, http.MethodDelete, url+"/api/sessions/"+own.session.ID.String(), "")
		if got, want := resp.StatusCode, http.StatusNoContent; got != want {
			t.Fatalf("status=%d, want %d", got, want)
		}
		if cookie := findCookie(resp, sessionCookie); cookie == nil || cookie.MaxAge >= 0 {
			t.Fatalf("cookie=%+v, want it cleared", cookie)
		}
		mustError(t, mustDo(t, client, http.MethodGet, url+"/api/session", ""), http.StatusUnauthorized, "You must be logged in.")
	})

	t.Run("ErrOtherUser", func(t *testing.T) {
		jo, ana := newClient(t), newClient(t)
		mustLogInWith(t, jo, url, "jo@example.com", "Firefox")
		anas := mustLogInWith(t, ana, url, "ana@example.com", "Safari")

		resp := mustDo(t, jo, http.MethodDelete, url+"/api/sessions/"+anas.session.ID.String(), "")
		mustError(t, resp, http.StatusNotFound, "Session not found.")
		if got := mustDo(t, ana, http.MethodGet, url+"/api/session", "").StatusCode; got != http.StatusOK {
			t.Fatalf("Ana's session: status=%d, want %d", got, http.StatusOK)
		}
	})

	t.Run("ErrInvalidID", func(t *testing.T) {
		client := newClient(t)
		mustLogInWith(t, client, url, "jo@example.com", "Firefox")

		resp := mustDo(t, client, http.MethodDelete, url+"/api/sessions/user_01m9v8b92xe71atb8rm422yxhq", "")
		mustError(t, resp, http.StatusBadRequest, "Invalid ID: want sess_ followed by 26 characters.")
	})
}

func TestSessionRevokeOthers(t *testing.T) {
	t.Parallel()

	url, dataDir := startServer(t)
	mustCreateUserWithPassword(t, dataDir, "jo@example.com", "correct horse battery staple")
	mustCreateUserWithPassword(t, dataDir, "ana@example.com", "correct horse battery staple")
	laptop, phone, tablet, ana := newClient(t), newClient(t), newClient(t), newClient(t)
	kept := mustLogInWith(t, laptop, url, "jo@example.com", "Firefox")
	mustLogInWith(t, phone, url, "jo@example.com", "Safari")
	mustLogInWith(t, tablet, url, "jo@example.com", "Chrome")
	mustLogInWith(t, ana, url, "ana@example.com", "Edge")

	resp := mustDo(t, laptop, http.MethodDelete, url+"/api/sessions", "")
	if got, want := resp.StatusCode, http.StatusNoContent; got != want {
		t.Fatalf("status=%d, want %d", got, want)
	}
	if findCookie(resp, sessionCookie) != nil {
		t.Fatal("logging out elsewhere set this session's cookie")
	}
	for _, client := range []*http.Client{phone, tablet} {
		mustError(t, mustDo(t, client, http.MethodGet, url+"/api/session", ""), http.StatusUnauthorized, "You must be logged in.")
	}
	if got := mustDo(t, ana, http.MethodGet, url+"/api/session", "").StatusCode; got != http.StatusOK {
		t.Fatalf("Ana's session: status=%d, want %d", got, http.StatusOK)
	}

	var list struct {
		Sessions []*deploykit.Session `json:"sessions"`
		N        int                  `json:"n"`
	}
	mustDecode(t, mustDo(t, laptop, http.MethodGet, url+"/api/sessions", ""), &list)
	if list.N != 1 || len(list.Sessions) != 1 || list.Sessions[0].ID != kept.session.ID {
		t.Fatalf("sessions=%+v, want only %s", list.Sessions, kept.session.ID)
	}
}

type loggedIn struct {
	session *deploykit.Session
	token   string
}

func mustLogInWith(tb testing.TB, client *http.Client, url, email, userAgent string) loggedIn {
	tb.Helper()
	body := fmt.Sprintf(`{"email":%q,"password":"correct horse battery staple"}`, email)
	req, err := http.NewRequest(http.MethodPost, url+"/api/session", strings.NewReader(body))
	if err != nil {
		tb.Fatal(err)
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		tb.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated {
		tb.Fatalf("log in as %s: status=%d: %s", email, resp.StatusCode, mustBody(tb, resp))
	}
	cookie := findCookie(resp, sessionCookie)
	if cookie == nil {
		tb.Fatal("no session cookie")
	}
	var session deploykit.Session
	mustDecode(tb, resp, &session)
	return loggedIn{session: &session, token: cookie.Value}
}

func mustCreateUserWithPassword(tb testing.TB, dataDir, email, password string) *deploykit.User {
	tb.Helper()
	return mustAddUserWithPassword(tb, sqlitetest.MustOpen(tb, filepath.Join(dataDir, "deploykit.db")), email, password)
}

func mustAddUserWithPassword(tb testing.TB, db *sqlite.DB, email, password string) *deploykit.User {
	tb.Helper()
	ctx := context.Background()
	users := sqlite.NewUserService(db)
	user := &deploykit.User{Name: "Jo", Email: email}
	if err := users.CreateUser(ctx, user); err != nil {
		tb.Fatal(err)
	}
	logins := deploykit.NewPasswordLogin(users, sqlite.NewPasswordService(db), sqlite.NewSessionService(db), &argon2.Hasher{Memory: 64, Time: 1, Threads: 1}, inmem.NewRateLimiter())
	if err := logins.SetPassword(ctx, user.ID, password); err != nil {
		tb.Fatal(err)
	}
	return user
}

func mustUnconfirmSessions(tb testing.TB, dataDir string) {
	tb.Helper()
	db := sqlitetest.MustOpen(tb, filepath.Join(dataDir, "deploykit.db"))
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		tb.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE sessions SET confirmed_at = '2000-01-01T00:00:00.000Z'`); err != nil {
		tb.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		tb.Fatal(err)
	}
}

func mustConfirm(tb testing.TB, client *http.Client, url, password string) {
	tb.Helper()
	resp := mustDo(tb, client, http.MethodPost, url+"/api/session/confirm", fmt.Sprintf(`{"password":%q}`, password))
	if resp.StatusCode != http.StatusOK {
		tb.Fatalf("confirm: status=%d, want %d: %s", resp.StatusCode, http.StatusOK, mustBody(tb, resp))
	}
}

func mustUnconfirmedError(tb testing.TB, resp *http.Response) {
	tb.Helper()
	if e := mustError(tb, resp, http.StatusForbidden, "Confirm it's you to continue."); e.Code != deploykit.EUNCONFIRMED {
		tb.Fatalf("code=%q, want %q", e.Code, deploykit.EUNCONFIRMED)
	}
}

func mustCreateUsers(tb testing.TB, dataDir string, n int) []string {
	tb.Helper()
	db := sqlitetest.MustOpen(tb, filepath.Join(dataDir, "deploykit.db"))
	emails := make([]string, n)
	for i := range n {
		emails[i] = fmt.Sprintf("user%d@example.com", i)
		mustAddUserWithPassword(tb, db, emails[i], "correct horse battery staple")
	}
	return emails
}

func newClient(tb testing.TB) *http.Client {
	tb.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		tb.Fatal(err)
	}
	return &http.Client{Jar: jar}
}

func mustDo(tb testing.TB, client *http.Client, method, url, body string) *http.Response {
	tb.Helper()
	req, err := http.NewRequest(method, url, bytes.NewBufferString(body))
	if err != nil {
		tb.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { resp.Body.Close() })
	return resp
}

func mustDecode(tb testing.TB, resp *http.Response, v any) {
	tb.Helper()
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		tb.Fatal(err)
	}
}

func mustBody(tb testing.TB, resp *http.Response) string {
	tb.Helper()
	defer resp.Body.Close()
	var b bytes.Buffer
	if _, err := b.ReadFrom(resp.Body); err != nil {
		tb.Fatal(err)
	}
	return b.String()
}

type apiError struct {
	Code    string                     `json:"code"`
	Message string                     `json:"message"`
	Params  map[string]any             `json:"params"`
	Fields  map[string][]apiFieldError `json:"fields"`
}

type apiFieldError struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Params  map[string]any `json:"params"`
}

func mustError(tb testing.TB, resp *http.Response, status int, message string) apiError {
	tb.Helper()
	body := mustBody(tb, resp)
	if resp.StatusCode != status {
		tb.Fatalf("status=%d, want %d: %s", resp.StatusCode, status, body)
	}
	var v struct {
		Error apiError `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		tb.Fatalf("decode %s: %v", body, err)
	}
	if v.Error.Code == "" || v.Error.Message != message {
		tb.Fatalf("error=%s, want message %q", body, message)
	}
	return v.Error
}

func mustFieldErrors(tb testing.TB, e apiError, want map[string][]string) {
	tb.Helper()
	got := map[string][]string{}
	for field, errs := range e.Fields {
		for _, f := range errs {
			got[field] = append(got[field], f.Code)
		}
	}
	if !reflect.DeepEqual(got, want) {
		tb.Fatalf("field codes=%v, want %v", got, want)
	}
}

func findCookie(resp *http.Response, name string) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestPrefixesFlag(t *testing.T) {
	t.Parallel()

	f, err := parsePrefixes("")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := f.String(), "127.0.0.0/8,::1/128,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,fc00::/7"; got != want {
		t.Fatalf("default: %q, want %q", got, want)
	}
	if !f.isDefault {
		t.Fatal("default not marked as the default, so it would be walked past one hop")
	}
	for _, v := range []string{"10.0.0.1", "none"} {
		if err := f.Set(v); err != nil {
			t.Fatal(err)
		}
	}
	if f.String() != "" {
		t.Fatalf("flag none: %q, want none", f.String())
	}
	if f.isDefault {
		t.Fatal("a flag left the list marked as the default")
	}
	if f, _ := parsePrefixes(" none "); f.String() != "" {
		t.Fatalf("env none: %q, want none", f.String())
	}
	if f, _ := parsePrefixes("::ffff:10.0.0.0/104"); f.String() != "10.0.0.0/8" {
		t.Fatalf("mapped: %q, want 10.0.0.0/8", f.String())
	}

	f, err = parsePrefixes("10.0.0.0/8, 192.168.1.1")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := f.String(), "10.0.0.0/8,192.168.1.1/32"; got != want {
		t.Fatalf("env: %q, want %q", got, want)
	}
	for _, s := range []string{"127.0.0.1", "fd00::/8"} {
		if err := f.Set(s); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := f.String(), "127.0.0.1/32,fd00::/8"; got != want {
		t.Fatalf("flags: %q, want %q", got, want)
	}
}
