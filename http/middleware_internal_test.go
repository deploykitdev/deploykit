package http

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestAuthenticate_Refuses(t *testing.T) {
	t.Parallel()

	broken := errors.New("disk on fire")
	secret, _ := deploykit.NewAccessTokenSecret()
	for _, tt := range []struct {
		name, header, value string
		sessions            *touchSessions
		tokens              *touchTokens
		status              int
		message             string
	}{
		{"TokenDeletedMeanwhile", "Authorization", "Bearer " + secret, nil, &touchTokens{token: &deploykit.AccessToken{}, touchErr: deploykit.Errorf(deploykit.ENOTFOUND, "Token not found.")}, http.StatusUnauthorized, "Invalid or expired access token."},
		{"TokenCantBeRead", "Authorization", "Bearer " + secret, nil, &touchTokens{findErr: broken}, http.StatusInternalServerError, "Internal error."},
		{"SessionCantBeRead", "Cookie", sessionCookie{}.name() + "=dks_token", &touchSessions{findErr: broken}, nil, http.StatusInternalServerError, "Internal error."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := authenticate(slog.New(slog.DiscardHandler), sessionCookie{}, tt.sessions, tt.tokens, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Error("the request went on")
			}))
			r := httptest.NewRequest(http.MethodGet, "/api/user", nil)
			r.Header.Set(tt.header, tt.value)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tt.status || !strings.Contains(w.Body.String(), tt.message) {
				t.Fatalf("status=%d body=%s, want %d %q", w.Code, w.Body, tt.status, tt.message)
			}
			if got := w.Result().Cookies(); len(got) != 0 {
				t.Fatalf("cookies=%v, want the session's left alone", got)
			}
		})
	}
}

type touchTokens struct {
	deploykit.AccessTokenService
	token    *deploykit.AccessToken
	findErr  error
	touchErr error
}

func (s *touchTokens) FindAccessTokenBySecret(context.Context, string) (*deploykit.AccessToken, error) {
	return s.token, s.findErr
}

func (s *touchTokens) TouchAccessToken(context.Context, *deploykit.AccessToken) error {
	return s.touchErr
}

type touchSessions struct {
	deploykit.SessionService
	session *deploykit.Session
	findErr error
	touch   func(*deploykit.Session) error
	touches int
}

func (s *touchSessions) FindSessionByToken(ctx context.Context, token string) (*deploykit.Session, error) {
	if s.findErr != nil {
		return nil, s.findErr
	}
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
