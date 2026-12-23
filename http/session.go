package http

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/deploykitdev/deploykit"
)

// A secure one is named with the __Host- prefix, which makes browsers
// accept it only with Secure, Path=/ and no Domain, so no other host and
// no plain-HTTP page can set or overwrite it. Being Secure, it needs HTTPS
// in front of the server; over plain HTTP, browsers keep it only for
// localhost, and not all of them do even that. Server.InsecureHTTP turns
// both off, under another name.
type sessionCookie struct {
	secure bool
}

func (c sessionCookie) name() string {
	if c.secure {
		return "__Host-deploykit_session"
	}
	return "deploykit_session"
}

func (c sessionCookie) read(r *http.Request) (string, bool) {
	cookie, err := r.Cookie(c.name())
	if err != nil {
		return "", false
	}
	return cookie.Value, true
}

func (c sessionCookie) set(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     c.name(),
		Value:    token,
		Path:     "/",
		Expires:  expires,
		Secure:   c.secure,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func (c sessionCookie) clear(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     c.name(),
		Path:     "/",
		MaxAge:   -1,
		Secure:   c.secure,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

// maxLoginBodyBytes bounds a login request, and the others that carry no
// more than a name, an email address and two passwords: room for the
// longest of each, JSON-escaped, and no more.
const maxLoginBodyBytes = 16 << 10

// The token goes only in the cookie, never
// in the body.
func handleSessionCreate(logger *slog.Logger, cookie sessionCookie, logins deploykit.LoginService) http.Handler {
	type request struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxLoginBodyBytes)
		req, err := decode[request](w, r)
		if err != nil {
			writeError(w, r, logger, deploykit.Errorf(deploykit.EINVALID, "Invalid JSON body."))
			return
		}

		session, token, err := logins.LogIn(r.Context(), deploykit.LoginAttempt{
			Email:     req.Email,
			Password:  req.Password,
			Client:    rateLimitKey(clientFromContext(r.Context())),
			UserAgent: r.UserAgent(),
		})
		if err != nil {
			writeError(w, r, logger, err)
			return
		}

		cookie.set(w, token, session.ExpiresAt)
		if err := encode(w, r, http.StatusCreated, session); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleSessionView(logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := encode(w, r, http.StatusOK, sessionFromContext(r.Context())); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleSessionConfirm(logger *slog.Logger, credentials deploykit.CredentialService) http.Handler {
	type request struct {
		Password string `json:"password"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxLoginBodyBytes)
		req, err := decode[request](w, r)
		if err != nil {
			writeError(w, r, logger, deploykit.Errorf(deploykit.EINVALID, "Invalid JSON body."))
			return
		}

		session := sessionFromContext(r.Context())
		if err := credentials.ConfirmPassword(r.Context(), session, req.Password); err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusOK, session); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleSessionDelete(logger *slog.Logger, cookie sessionCookie, sessions deploykit.SessionService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session := sessionFromContext(r.Context())
		if err := sessions.DeleteSession(r.Context(), session.UserID, session.ID); err != nil {
			writeError(w, r, logger, err)
			return
		}
		cookie.clear(w)
		w.WriteHeader(http.StatusNoContent)
	})
}

func handleSessionIndex(logger *slog.Logger, sessions deploykit.SessionService) http.Handler {
	type response struct {
		Sessions []*deploykit.Session `json:"sessions"`
		N        int                  `json:"n"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list, n, err := sessions.FindSessions(r.Context(), userFromContext(r.Context()).ID, deploykit.SessionFilter{})
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if list == nil {
			list = []*deploykit.Session{} // [] in JSON, never null
		}
		if err := encode(w, r, http.StatusOK, response{Sessions: list, N: n}); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleSessionRevoke(logger *slog.Logger, cookie sessionCookie, sessions deploykit.SessionService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := deploykit.ParseID[deploykit.Session](r.PathValue("id"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := sessions.DeleteSession(r.Context(), userFromContext(r.Context()).ID, id); err != nil {
			writeError(w, r, logger, err)
			return
		}
		if sessionFromContext(r.Context()).ID == id {
			cookie.clear(w)
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func handleSessionRevokeOthers(logger *slog.Logger, sessions deploykit.SessionService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if err := sessions.DeleteUserSessions(ctx, userFromContext(ctx).ID, sessionFromContext(ctx).ID); err != nil {
			writeError(w, r, logger, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
