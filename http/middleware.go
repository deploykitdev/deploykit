package http

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/deploykitdev/deploykit"
)

func logRequests(logger *slog.Logger, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		h.ServeHTTP(rec, r)
		logger.InfoContext(r.Context(), "request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration", time.Since(start),
		)
	})
}

func recoverPanics(logger *slog.Logger, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler {
				panic(v)
			}
			writeError(w, r, logger, fmt.Errorf("panic: %v\n%s", v, debug.Stack()))
		}()
		h.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

// A request without a valid cookie goes on anonymous;
// requireAuth turns it away where a user is needed. A request with a Bearer
// token is authenticated by it alone, never by a cookie sent beside it, so
// a program never acts as whoever's browser it runs in. Other schemes are
// left to the cookie: a proxy's Basic auth reaches here on every request.
func authenticate(logger *slog.Logger, cookie sessionCookie, sessions deploykit.SessionService, tokens deploykit.AccessTokenService, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if secret, ok := bearerToken(r); ok {
			authenticateAccessToken(w, r, logger, tokens, secret, h)
			return
		}
		token, ok := cookie.read(r)
		if !ok {
			h.ServeHTTP(w, r)
			return
		}
		session, err := sessions.FindSessionByToken(r.Context(), token)
		if deploykit.ErrorCode(err) == deploykit.ENOTFOUND {
			cookie.clear(w)
			h.ServeHTTP(w, r)
			return
		}
		if err != nil {
			writeError(w, r, logger, fmt.Errorf("authenticate: %w", err))
			return
		}
		if session.NeedsTouch(time.Now()) {
			err := sessions.TouchSession(r.Context(), session)
			switch {
			case deploykit.ErrorCode(err) == deploykit.ENOTFOUND:
				// It expired, or was ended, since it was found.
				cookie.clear(w)
				h.ServeHTTP(w, r)
				return
			case err != nil:
				// Only bookkeeping failed: the session is still good until
				// the expiry the cookie has.
				logger.ErrorContext(r.Context(), "touch session", "err", err)
			default:
				cookie.set(w, token, session.ExpiresAt)
			}
		}
		ctx := newContextWithSession(r.Context(), session)
		ctx = newContextWithUser(ctx, session.User)
		h.ServeHTTP(w, r.WithContext(ctx))
	})
}

func bearerToken(r *http.Request) (string, bool) {
	scheme, secret, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	return secret, strings.EqualFold(scheme, "Bearer")
}

func authenticateAccessToken(w http.ResponseWriter, r *http.Request, logger *slog.Logger, tokens deploykit.AccessTokenService, secret string, h http.Handler) {
	refuse := func() {
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		writeError(w, r, logger, deploykit.Errorf(deploykit.EUNAUTHORIZED, "Invalid or expired access token."))
	}
	if len(secret) != deploykit.AccessTokenSecretLen {
		refuse()
		return
	}
	token, err := tokens.FindAccessTokenBySecret(r.Context(), secret)
	if deploykit.ErrorCode(err) == deploykit.ENOTFOUND {
		refuse()
		return
	}
	if err != nil {
		writeError(w, r, logger, fmt.Errorf("authenticate: %w", err))
		return
	}
	if token.NeedsTouch(time.Now()) {
		err := tokens.TouchAccessToken(r.Context(), token)
		switch {
		case deploykit.ErrorCode(err) == deploykit.ENOTFOUND:
			// It expired, or was deleted, since it was found.
			refuse()
			return
		case err != nil:
			logger.ErrorContext(r.Context(), "touch access token", "err", err)
		}
	}
	ctx := newContextWithAccessToken(r.Context(), token)
	ctx = newContextWithUser(ctx, token.User)
	h.ServeHTTP(w, r.WithContext(ctx))
}

func handleCrossOriginDenied(logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, logger, deploykit.Errorf(deploykit.EFORBIDDEN, "Cross-origin request refused."))
	})
}

func requireAuth(logger *slog.Logger, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if userFromContext(r.Context()) == nil {
			writeError(w, r, logger, deploykit.Errorf(deploykit.EUNAUTHORIZED, "You must be logged in."))
			return
		}
		h.ServeHTTP(w, r)
	})
}

// requireSession refuses a request authenticated by an access token, so a
// leaked token can't make more tokens or lock its owner out.
func requireSession(logger *slog.Logger, h http.Handler) http.Handler {
	return requireAuth(logger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if sessionFromContext(r.Context()) == nil {
			writeError(w, r, logger, deploykit.Errorf(deploykit.EFORBIDDEN, "An access token can't do this. Log in to the dashboard instead."))
			return
		}
		h.ServeHTTP(w, r)
	}))
}

func requireConfirmed(logger *slog.Logger, h http.Handler) http.Handler {
	return requireSession(logger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !sessionFromContext(r.Context()).Confirmed(time.Now()) {
			writeError(w, r, logger, deploykit.Errorf(deploykit.EUNCONFIRMED, "Confirm it's you to continue."))
			return
		}
		h.ServeHTTP(w, r)
	}))
}

func requireMember(logger *slog.Logger, members deploykit.MemberService, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		orgID, err := deploykit.ParseID[deploykit.Organization](r.PathValue("organization"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		userID := userFromContext(r.Context()).ID
		list, _, err := members.FindMembers(r.Context(), orgID, deploykit.MemberFilter{UserID: &userID, Limit: 1})
		if err != nil {
			writeError(w, r, logger, fmt.Errorf("find member: %w", err))
			return
		}
		if len(list) == 0 {
			writeError(w, r, logger, deploykit.Errorf(deploykit.ENOTFOUND, "Organization not found."))
			return
		}
		h.ServeHTTP(w, r.WithContext(newContextWithMember(r.Context(), list[0])))
	})
}
