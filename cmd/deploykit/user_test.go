package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/deploykitdev/deploykit"
)

func TestUserCreate(t *testing.T) {
	t.Parallel()

	const jo = `{"name":"Jo","email":"jo@example.com","password":"correct horse battery staple"}`
	const ana = `{"name":"Ana","email":"ana@example.com","password":"correct horse battery staple"}`

	t.Run("FirstUser", func(t *testing.T) {
		t.Parallel()
		url, _ := startServer(t)
		client := newClient(t)
		mustSignupState(t, url, deploykit.SignupState{Open: true, FirstUser: true})

		resp := mustDo(t, client, http.MethodPost, url+"/api/users", jo)
		if got, want := resp.StatusCode, http.StatusCreated; got != want {
			t.Fatalf("status=%d, want %d: %s", got, want, mustBody(t, resp))
		}
		if findCookie(resp, sessionCookie) == nil {
			t.Fatal("no session cookie")
		}
		var session deploykit.Session
		mustDecode(t, resp, &session)
		if session.User == nil || session.User.Name != "Jo" {
			t.Fatalf("session=%+v, want Jo's", session)
		}

		var current deploykit.Session
		mustDecode(t, mustDo(t, client, http.MethodGet, url+"/api/session", ""), &current)
		if current.ID != session.ID {
			t.Fatalf("logged in as session %s, want %s", current.ID, session.ID)
		}

		mustSignupState(t, url, deploykit.SignupState{})
		resp = mustDo(t, newClient(t), http.MethodPost, url+"/api/users", ana)
		mustError(t, resp, http.StatusForbidden, "Registration is closed.")
	})

	t.Run("AllowSignup", func(t *testing.T) {
		t.Parallel()
		url, _ := startServer(t, "--allow-signup")
		for _, body := range []string{jo, ana} {
			if resp := mustDo(t, newClient(t), http.MethodPost, url+"/api/users", body); resp.StatusCode != http.StatusCreated {
				t.Fatalf("status=%d, want %d: %s", resp.StatusCode, http.StatusCreated, mustBody(t, resp))
			}
		}
		mustSignupState(t, url, deploykit.SignupState{Open: true})

		t.Run("ErrEmailTaken", func(t *testing.T) {
			resp := mustDo(t, newClient(t), http.MethodPost, url+"/api/users", strings.Replace(jo, "jo@", "JO@", 1))
			if got, want := resp.StatusCode, http.StatusConflict; got != want {
				t.Fatalf("status=%d, want %d", got, want)
			}
			want := `{"error":{"code":"conflict","message":"This email address already has an account.",` +
				`"fields":{"email":[{"code":"taken","message":"This email address already has an account."}]}}}` + "\n"
			if got := mustBody(t, resp); got != want {
				t.Fatalf("body=%s, want %s", got, want)
			}
		})
	})

	t.Run("ErrInvalid", func(t *testing.T) {
		t.Parallel()
		url, _ := startServer(t)
		resp := mustDo(t, newClient(t), http.MethodPost, url+"/api/users", `{"name":"Jo","email":"jo@example.com","password":"short"}`)
		e := mustError(t, resp, http.StatusBadRequest, "Check the fields below.")
		mustFieldErrors(t, e, map[string][]string{"password": {deploykit.FieldTooShort}})
		f := e.Fields["password"][0]
		if f.Message != "Use at least 12 characters." || f.Params["min"] != float64(deploykit.MinPasswordLen) {
			t.Fatalf("password error=%+v, want the minimum, 12", f)
		}

		resp = mustDo(t, newClient(t), http.MethodPost, url+"/api/users", `{"name":" ","email":"jo","password":""}`)
		e = mustError(t, resp, http.StatusBadRequest, "Check the fields below.")
		mustFieldErrors(t, e, map[string][]string{
			"name":     {deploykit.FieldRequired},
			"email":    {deploykit.FieldInvalid},
			"password": {deploykit.FieldRequired},
		})
		if got, want := e.Fields["name"][0].Message, "Enter a name."; got != want {
			t.Fatalf("name message=%q, want %q", got, want)
		}

		mustSignupState(t, url, deploykit.SignupState{Open: true, FirstUser: true})
	})

	t.Run("ErrRateLimit", func(t *testing.T) {
		t.Parallel()
		url, _ := startServer(t)
		for i := range 10 {
			mustDo(t, newClient(t), http.MethodPost, url+"/api/users", fmt.Sprintf(`{"name":"U","email":"u%d@example.com","password":"short"}`, i))
		}
		resp := mustDo(t, newClient(t), http.MethodPost, url+"/api/users", jo)
		if got := resp.Header.Get("Retry-After"); got == "" {
			t.Fatal("no Retry-After")
		}
		e := mustError(t, resp, http.StatusTooManyRequests, "Too many attempts. Try again in 6 seconds.")
		if got, want := e.Params["seconds"], float64(6); got != want {
			t.Fatalf("seconds=%v, want %v", got, want)
		}
		resp = mustDo(t, newClient(t), http.MethodPost, url+"/api/session", `{"email":"jo@example.com","password":"correct horse battery staple"}`)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("login after signups: status=%d, want %d", resp.StatusCode, http.StatusUnauthorized)
		}
	})
}

func TestUserUpdate(t *testing.T) {
	t.Parallel()

	url, dataDir := startServer(t)
	mustCreateUserWithPassword(t, dataDir, "jo@example.com", "correct horse battery staple")

	t.Run("ErrInvalid", func(t *testing.T) {
		client := mustLogIn(t, url, "jo@example.com", "correct horse battery staple")

		resp := mustDo(t, client, http.MethodPatch, url+"/api/user", `{"name":" "}`)
		e := mustError(t, resp, http.StatusBadRequest, "Check the fields below.")
		mustFieldErrors(t, e, map[string][]string{"name": {deploykit.FieldRequired}})

		resp = mustDo(t, client, http.MethodPatch, url+"/api/user", `{"name":`)
		mustError(t, resp, http.StatusBadRequest, "Invalid JSON body.")
	})

	t.Run("OK", func(t *testing.T) {
		client := mustLogIn(t, url, "jo@example.com", "correct horse battery staple")

		resp := mustDo(t, client, http.MethodPatch, url+"/api/user", `{"name":" Joanna "}`)
		if got, want := resp.StatusCode, http.StatusOK; got != want {
			t.Fatalf("status=%d, want %d: %s", got, want, mustBody(t, resp))
		}
		var user deploykit.User
		mustDecode(t, resp, &user)
		if user.Name != "Joanna" || user.Email != "jo@example.com" {
			t.Fatalf("user=%+v, want Joanna at jo@example.com", user)
		}
		var session deploykit.Session
		mustDecode(t, mustDo(t, client, http.MethodGet, url+"/api/session", ""), &session)
		if session.User == nil || session.User.Name != "Joanna" {
			t.Fatalf("session=%+v, want Joanna's", session)
		}

		resp = mustDo(t, client, http.MethodPatch, url+"/api/user", `{"email":"joanna@example.com"}`)
		mustDecode(t, resp, &user)
		if resp.StatusCode != http.StatusOK || user.Name != "Joanna" || user.Email != "jo@example.com" {
			t.Fatalf("status=%d user=%+v, want 200 and Joanna at jo@example.com", resp.StatusCode, user)
		}
	})
}

func TestUserEmailUpdate(t *testing.T) {
	t.Parallel()

	url, dataDir := startServer(t)
	mustCreateUserWithPassword(t, dataDir, "jo@example.com", "correct horse battery staple")
	mustCreateUserWithPassword(t, dataDir, "ana@example.com", "correct horse battery staple")
	mustCreateUserWithPassword(t, dataDir, "cy@example.com", "correct horse battery staple")

	t.Run("ErrInvalid", func(t *testing.T) {
		client := mustLogIn(t, url, "jo@example.com", "correct horse battery staple")

		resp := mustDo(t, client, http.MethodPut, url+"/api/user/email", `{"email":"joanna"}`)
		e := mustError(t, resp, http.StatusBadRequest, "Check the fields below.")
		mustFieldErrors(t, e, map[string][]string{"email": {deploykit.FieldInvalid}})
	})

	t.Run("ErrEmailTaken", func(t *testing.T) {
		client := mustLogIn(t, url, "jo@example.com", "correct horse battery staple")

		resp := mustDo(t, client, http.MethodPut, url+"/api/user/email", `{"email":"ANA@example.com"}`)
		e := mustError(t, resp, http.StatusConflict, "This email address already has an account.")
		mustFieldErrors(t, e, map[string][]string{"email": {deploykit.FieldTaken}})
	})

	t.Run("ErrUnconfirmed", func(t *testing.T) {
		client := mustLogIn(t, url, "cy@example.com", "correct horse battery staple")
		mustUnconfirmSessions(t, dataDir)

		mustUnconfirmedError(t, mustDo(t, client, http.MethodPut, url+"/api/user/email", `{"email":"cyd@example.com"}`))
		mustLogIn(t, url, "cy@example.com", "correct horse battery staple")

		mustConfirm(t, client, url, "correct horse battery staple")
		if resp := mustDo(t, client, http.MethodPut, url+"/api/user/email", `{"email":"cyd@example.com"}`); resp.StatusCode != http.StatusOK {
			t.Fatalf("after confirming: status=%d, want %d: %s", resp.StatusCode, http.StatusOK, mustBody(t, resp))
		}
	})

	t.Run("OK", func(t *testing.T) {
		client := mustLogIn(t, url, "jo@example.com", "correct horse battery staple")

		resp := mustDo(t, client, http.MethodPut, url+"/api/user/email", `{"email":" joanna@example.com "}`)
		if got, want := resp.StatusCode, http.StatusOK; got != want {
			t.Fatalf("status=%d, want %d: %s", got, want, mustBody(t, resp))
		}
		var user deploykit.User
		mustDecode(t, resp, &user)
		if user.Email != "joanna@example.com" || user.Name != "Jo" {
			t.Fatalf("user=%+v, want Jo at joanna@example.com", user)
		}
		mustLogIn(t, url, "joanna@example.com", "correct horse battery staple")
	})
}

func TestUserPasswordUpdate(t *testing.T) {
	t.Parallel()

	url, dataDir := startServer(t)
	mustCreateUserWithPassword(t, dataDir, "jo@example.com", "correct horse battery staple")
	mustCreateUserWithPassword(t, dataDir, "cy@example.com", "correct horse battery staple")

	t.Run("ErrInvalid", func(t *testing.T) {
		client := mustLogIn(t, url, "jo@example.com", "correct horse battery staple")

		resp := mustDo(t, client, http.MethodPut, url+"/api/user/password", `{"password":"short"}`)
		e := mustError(t, resp, http.StatusBadRequest, "Check the fields below.")
		mustFieldErrors(t, e, map[string][]string{"password": {deploykit.FieldTooShort}})
	})

	t.Run("ErrUnconfirmed", func(t *testing.T) {
		client := mustLogIn(t, url, "cy@example.com", "correct horse battery staple")
		other := mustLogIn(t, url, "cy@example.com", "correct horse battery staple")
		mustUnconfirmSessions(t, dataDir)

		mustUnconfirmedError(t, mustDo(t, client, http.MethodPut, url+"/api/user/password", `{"password":"a new and longer passphrase"}`))
		mustLogIn(t, url, "cy@example.com", "correct horse battery staple")
		if resp := mustDo(t, other, http.MethodGet, url+"/api/session", ""); resp.StatusCode != http.StatusOK {
			t.Fatalf("another session: status=%d, want %d", resp.StatusCode, http.StatusOK)
		}
	})

	t.Run("OK", func(t *testing.T) {
		client := mustLogIn(t, url, "jo@example.com", "correct horse battery staple")
		other := mustLogIn(t, url, "jo@example.com", "correct horse battery staple")

		resp := mustDo(t, client, http.MethodPut, url+"/api/user/password", `{"password":"a new and longer passphrase"}`)
		if got, want := resp.StatusCode, http.StatusNoContent; got != want {
			t.Fatalf("status=%d, want %d: %s", got, want, mustBody(t, resp))
		}
		if resp := mustDo(t, client, http.MethodGet, url+"/api/session", ""); resp.StatusCode != http.StatusOK {
			t.Fatalf("this session: status=%d, want %d", resp.StatusCode, http.StatusOK)
		}
		resp = mustDo(t, other, http.MethodGet, url+"/api/session", "")
		mustError(t, resp, http.StatusUnauthorized, "You must be logged in.")

		resp = mustDo(t, newClient(t), http.MethodPost, url+"/api/session", `{"email":"jo@example.com","password":"correct horse battery staple"}`)
		mustError(t, resp, http.StatusUnauthorized, "Invalid email address or password.")
		mustLogIn(t, url, "jo@example.com", "a new and longer passphrase")
	})
}

func mustSignupState(tb testing.TB, url string, want deploykit.SignupState) {
	tb.Helper()
	resp := mustDo(tb, newClient(tb), http.MethodGet, url+"/api/signup", "")
	var got deploykit.SignupState
	mustDecode(tb, resp, &got)
	if got != want {
		tb.Fatalf("signup state=%+v, want %+v", got, want)
	}
}

func mustLogIn(tb testing.TB, url, email, password string) *http.Client {
	tb.Helper()
	client := newClient(tb)
	resp := mustDo(tb, client, http.MethodPost, url+"/api/session", fmt.Sprintf(`{"email":%q,"password":%q}`, email, password))
	if resp.StatusCode != http.StatusCreated {
		tb.Fatalf("log in: status=%d, want %d: %s", resp.StatusCode, http.StatusCreated, mustBody(tb, resp))
	}
	return client
}
