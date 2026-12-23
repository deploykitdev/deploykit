package http

import (
	"log/slog"
	"net/http"

	"github.com/deploykitdev/deploykit"
)

func handleUserCreate(logger *slog.Logger, cookie sessionCookie, signups deploykit.SignupService) http.Handler {
	type request struct {
		Name     string `json:"name"`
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

		session, token, err := signups.SignUp(r.Context(), deploykit.Signup{
			Name:      req.Name,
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

func handleUserView(logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := encode(w, r, http.StatusOK, userFromContext(r.Context())); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleUserUpdate(logger *slog.Logger, users deploykit.UserService) http.Handler {
	type request struct {
		Name *string `json:"name"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxLoginBodyBytes)
		req, err := decode[request](w, r)
		if err != nil {
			writeError(w, r, logger, deploykit.Errorf(deploykit.EINVALID, "Invalid JSON body."))
			return
		}

		user, err := users.UpdateUser(r.Context(), userFromContext(r.Context()).ID, deploykit.UserUpdate{Name: req.Name})
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusOK, user); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleUserEmailUpdate(logger *slog.Logger, users deploykit.UserService) http.Handler {
	type request struct {
		Email string `json:"email"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxLoginBodyBytes)
		req, err := decode[request](w, r)
		if err != nil {
			writeError(w, r, logger, deploykit.Errorf(deploykit.EINVALID, "Invalid JSON body."))
			return
		}

		user, err := users.UpdateUser(r.Context(), userFromContext(r.Context()).ID, deploykit.UserUpdate{Email: &req.Email})
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusOK, user); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleUserPasswordUpdate(logger *slog.Logger, credentials deploykit.CredentialService) http.Handler {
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

		if err := credentials.ChangePassword(r.Context(), userFromContext(r.Context()), sessionFromContext(r.Context()).ID, req.Password); err != nil {
			writeError(w, r, logger, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// The body is read to one byte past the largest upload, so a larger one
// is refused as too large without being read in full.
func handleUserAvatarUpdate(logger *slog.Logger, avatars deploykit.AvatarService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := http.MaxBytesReader(w, r.Body, deploykit.MaxAvatarUploadLen+1)
		user, err := avatars.SetAvatar(r.Context(), userFromContext(r.Context()), body)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusOK, user); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleUserAvatarDelete(logger *slog.Logger, avatars deploykit.AvatarService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, err := avatars.RemoveAvatar(r.Context(), userFromContext(r.Context()))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusOK, user); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleSignupView(logger *slog.Logger, signups deploykit.SignupService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state, err := signups.SignupState(r.Context())
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusOK, state); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}
