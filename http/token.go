package http

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/deploykitdev/deploykit"
)

func handleAccessTokenIndex(logger *slog.Logger, tokens deploykit.AccessTokenService) http.Handler {
	type response struct {
		Tokens []*deploykit.AccessToken `json:"tokens"`
		N      int                      `json:"n"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list, n, err := tokens.FindAccessTokens(r.Context(), userFromContext(r.Context()).ID, deploykit.AccessTokenFilter{})
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if list == nil {
			list = []*deploykit.AccessToken{} // [] in JSON, never null
		}
		if err := encode(w, r, http.StatusOK, response{Tokens: list, N: n}); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleAccessTokenCreate(logger *slog.Logger, tokens deploykit.AccessTokenService) http.Handler {
	type request struct {
		Name      string    `json:"name"`
		ExpiresAt time.Time `json:"expiresAt"`
	}
	type response struct {
		Token  *deploykit.AccessToken `json:"token"`
		Secret string                 `json:"secret"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxLoginBodyBytes)
		req, err := decode[request](w, r)
		if err != nil {
			writeError(w, r, logger, deploykit.Errorf(deploykit.EINVALID, "Invalid JSON body."))
			return
		}

		token := &deploykit.AccessToken{UserID: userFromContext(r.Context()).ID, Name: req.Name, ExpiresAt: req.ExpiresAt}
		secret, err := tokens.CreateAccessToken(r.Context(), token)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusCreated, response{Token: token, Secret: secret}); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleAccessTokenDelete(logger *slog.Logger, tokens deploykit.AccessTokenService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := deploykit.ParseID[deploykit.AccessToken](r.PathValue("id"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := tokens.DeleteAccessToken(r.Context(), userFromContext(r.Context()).ID, id); err != nil {
			writeError(w, r, logger, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func handleCurrentAccessTokenDelete(logger *slog.Logger, tokens deploykit.AccessTokenService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := accessTokenFromContext(r.Context())
		if token == nil {
			writeError(w, r, logger, deploykit.Errorf(deploykit.EINVALID, "This request has no access token to delete."))
			return
		}
		if err := tokens.DeleteAccessToken(r.Context(), token.UserID, token.ID); err != nil {
			writeError(w, r, logger, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
