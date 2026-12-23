package http

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/deploykitdev/deploykit"
)

var (
	deviceStartLimit   = deploykit.Limit{Burst: 5, Every: time.Minute}
	deviceCollectLimit = deploykit.Limit{Burst: 30, Every: 2 * time.Second}
	deviceCodeLimit    = deploykit.Limit{Burst: 10, Every: time.Minute}
)

const maxDeviceLoginBodyBytes = 4 << 10

func limitDeviceCodes(logger *slog.Logger, limiter deploykit.RateLimiter, h http.Handler) http.Handler {
	return limitByKey(logger, limiter, deviceCodeLimit, func(r *http.Request) string {
		return "device-code:" + userFromContext(r.Context()).ID.String()
	}, h)
}

type deviceLoginStarted struct {
	Secret          string `json:"secret"`
	Code            string `json:"code"`
	ExpiresSeconds  int    `json:"expiresSeconds"`
	IntervalSeconds int    `json:"intervalSeconds"`
}

type deviceLoginCollected struct {
	Status string                 `json:"status"`
	Token  *deploykit.AccessToken `json:"token,omitempty"`
	Secret string                 `json:"secret,omitempty"`
}

const (
	deviceLoginPending  = "pending"
	deviceLoginApproved = "approved"
)

type deviceLoginName struct {
	Name string `json:"name"`
}

type deviceLoginSecret struct {
	Secret string `json:"secret"`
}

type deviceLoginCode struct {
	Code string `json:"code"`
}

func handleDeviceLoginCreate(logger *slog.Logger, logins deploykit.DeviceLoginService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req, ok := decodeDeviceLogin[deviceLoginName](w, r, logger)
		if !ok {
			return
		}
		login := &deploykit.DeviceLogin{Name: req.Name, Client: ClientKey(r)}
		secret, code, err := logins.CreateDeviceLogin(r.Context(), login)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusCreated, deviceLoginStarted{
			Secret:          secret,
			Code:            code,
			ExpiresSeconds:  int(deploykit.DeviceLoginLifetime.Seconds()),
			IntervalSeconds: int(deploykit.DeviceLoginPollInterval.Seconds()),
		}); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleDeviceLoginCollect(logger *slog.Logger, logins deploykit.DeviceLoginService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req, ok := decodeDeviceLogin[deviceLoginSecret](w, r, logger)
		if !ok {
			return
		}
		result, err := logins.CollectDeviceLogin(r.Context(), req.Secret)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		resp := deviceLoginCollected{Status: deviceLoginPending}
		if !result.Pending() {
			resp = deviceLoginCollected{Status: deviceLoginApproved, Token: result.Token, Secret: result.Secret}
		}
		if err := encode(w, r, http.StatusOK, resp); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleDeviceLoginLookup(logger *slog.Logger, logins deploykit.DeviceLoginService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req, ok := decodeDeviceLogin[deviceLoginCode](w, r, logger)
		if !ok {
			return
		}
		login, err := logins.FindPendingDeviceLogin(r.Context(), req.Code)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusOK, login); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleDeviceLoginApprove(logger *slog.Logger, logins deploykit.DeviceLoginService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req, ok := decodeDeviceLogin[deviceLoginCode](w, r, logger)
		if !ok {
			return
		}
		if err := logins.ApproveDeviceLogin(r.Context(), userFromContext(r.Context()).ID, req.Code); err != nil {
			writeError(w, r, logger, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func handleDeviceLoginRefuse(logger *slog.Logger, logins deploykit.DeviceLoginService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req, ok := decodeDeviceLogin[deviceLoginCode](w, r, logger)
		if !ok {
			return
		}
		if err := logins.RefuseDeviceLogin(r.Context(), req.Code); err != nil {
			writeError(w, r, logger, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func decodeDeviceLogin[T any](w http.ResponseWriter, r *http.Request, logger *slog.Logger) (T, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxDeviceLoginBodyBytes)
	req, err := decode[T](w, r)
	if err != nil {
		writeError(w, r, logger, deploykit.Errorf(deploykit.EINVALID, "Invalid JSON body."))
		return req, false
	}
	return req, true
}
