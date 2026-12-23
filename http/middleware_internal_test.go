package http

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
)

func TestAuthenticate_TouchSession(t *testing.T) {
	t.Parallel()

	cookie := sessionCookie{secure: true}
	user := &deploykit.User{ID: deploykit.NewID[deploykit.User](&deploykit.IDGenerator{}, time.Now()), Name: "Jo"}
	serve := func(t *testing.T, sessions *touchSessions) (*http.Response, *deploykit.Session) {
		t.Helper()
		var seen *deploykit.Session
		h := authenticate(slog.New(slog.DiscardHandler), cookie, sessions, nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen = sessionFromContext(r.Context())
			w.WriteHeader(http.StatusOK)
		}))
		r := httptest.NewRequest(http.MethodGet, "/api/session", nil)
		r.AddCookie(&http.Cookie{Name: cookie.name(), Value: "dks_token"})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Result(), seen
	}
	stale := func() *deploykit.Session {
		activeAt := time.Now().Add(-deploykit.SessionActiveInterval - time.Second)
		return &deploykit.Session{UserID: user.ID, User: user, ActiveAt: activeAt, ExpiresAt: activeAt.Add(deploykit.SessionLifetime)}
	}

	t.Run("OK", func(t *testing.T) {
		sessions := &touchSessions{session: stale(), touch: func(s *deploykit.Session) error {
			s.ActiveAt = time.Now()
			s.ExpiresAt = s.ActiveAt.Add(deploykit.SessionLifetime)
			return nil
		}}
		resp, seen := serve(t, sessions)
		if sessions.touches != 1 {
			t.Fatalf("touches=%d, want 1", sessions.touches)
		}
		if seen == nil || !seen.ExpiresAt.After(sessions.session.ExpiresAt) {
			t.Fatalf("session=%+v, want the touched one", seen)
		}
		c := findCookie(resp, cookie.name())
		if c == nil || c.Value != "dks_token" || c.Expires.Unix() != seen.ExpiresAt.Unix() {
			t.Fatalf("cookie=%+v, want the token until %v", c, seen.ExpiresAt)
		}
	})

	t.Run("Fresh", func(t *testing.T) {
		session := stale()
		session.ActiveAt = time.Now()
		sessions := &touchSessions{session: session}
		resp, seen := serve(t, sessions)
		if sessions.touches != 0 {
			t.Fatalf("touches=%d, want 0", sessions.touches)
		}
		if seen == nil {
			t.Fatal("request went on without its session")
		}
		if got := resp.Header.Values("Set-Cookie"); len(got) != 0 {
			t.Fatalf("Set-Cookie=%q, want none", got)
		}
	})

	t.Run("ErrTouchNotFound", func(t *testing.T) {
		sessions := &touchSessions{session: stale(), touch: func(*deploykit.Session) error {
			return deploykit.Errorf(deploykit.ENOTFOUND, "Session not found.")
		}}
		resp, seen := serve(t, sessions)
		if seen != nil {
			t.Fatalf("session=%+v, want none", seen)
		}
		if c := findCookie(resp, cookie.name()); c == nil || c.MaxAge >= 0 {
			t.Fatalf("cookie=%+v, want it cleared", c)
		}
	})

	t.Run("ErrTouchFails", func(t *testing.T) {
		sessions := &touchSessions{session: stale(), touch: func(*deploykit.Session) error {
			return errors.New("disk on fire")
		}}
		resp, seen := serve(t, sessions)
		if resp.StatusCode != http.StatusOK || seen == nil {
			t.Fatalf("status=%d session=%+v, want 200 with the session", resp.StatusCode, seen)
		}
		if got := resp.Header.Values("Set-Cookie"); len(got) != 0 {
			t.Fatalf("Set-Cookie=%q, want none", got)
		}
	})
}

type touchSessions struct {
	deploykit.SessionService
	session *deploykit.Session
	touch   func(*deploykit.Session) error
	touches int
}

func (s *touchSessions) FindSessionByToken(ctx context.Context, token string) (*deploykit.Session, error) {
	session := *s.session
	return &session, nil
}

func (s *touchSessions) TouchSession(ctx context.Context, session *deploykit.Session) error {
	s.touches++
	return s.touch(session)
}

func findCookie(resp *http.Response, name string) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}
