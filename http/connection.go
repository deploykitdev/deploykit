package http

import (
	"log/slog"
	"net/http"

	"github.com/deploykitdev/deploykit"
)

// maxConnectionBodyBytes leaves room for a few credentials of
// MaxCredentialLen, JSON-escaped.
const maxConnectionBodyBytes = 32 << 10

var errChangeConnections = deploykit.Errorf(deploykit.EFORBIDDEN, "Only owners and admins can change connections.")

func handleProviderIndex(logger *slog.Logger, clouds deploykit.CloudService) http.Handler {
	type response struct {
		Providers []deploykit.ProviderInfo `json:"providers"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list := clouds.Providers()
		for i := range list {
			if list[i].Capabilities == nil {
				list[i].Capabilities = []deploykit.Capability{}
			}
			if list[i].Fields == nil {
				list[i].Fields = []deploykit.CredentialField{}
			}
		}
		if err := encode(w, r, http.StatusOK, response{Providers: list}); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleConnectionIndex(logger *slog.Logger, connections deploykit.ConnectionService) http.Handler {
	type response struct {
		Connections []*deploykit.Connection `json:"connections"`
		N           int                     `json:"n"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list, n, err := connections.FindConnections(r.Context(), memberFromContext(r.Context()).OrganizationID, deploykit.ConnectionFilter{})
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if list == nil {
			list = []*deploykit.Connection{}
		}
		if err := encode(w, r, http.StatusOK, response{Connections: list, N: n}); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleConnectionCreate(logger *slog.Logger, clouds deploykit.CloudService) http.Handler {
	type request struct {
		Provider    string                `json:"provider"`
		Name        string                `json:"name"`
		Credentials deploykit.Credentials `json:"credentials"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		member := memberFromContext(r.Context())
		if !deploykit.CanChangeConnections(member) {
			writeError(w, r, logger, errChangeConnections)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxConnectionBodyBytes)
		req, err := decode[request](w, r)
		if err != nil {
			writeError(w, r, logger, deploykit.Errorf(deploykit.EINVALID, "Invalid JSON body."))
			return
		}

		conn := &deploykit.Connection{Provider: req.Provider, Name: req.Name}
		if err := clouds.Connect(r.Context(), member.OrganizationID, conn, req.Credentials); err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusCreated, conn); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleConnectionView(logger *slog.Logger, connections deploykit.ConnectionService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := deploykit.ParseID[deploykit.Connection](r.PathValue("connection"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		conn, err := connections.FindConnectionByID(r.Context(), memberFromContext(r.Context()).OrganizationID, id)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusOK, conn); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleConnectionUpdate(logger *slog.Logger, clouds deploykit.CloudService) http.Handler {
	type request struct {
		Name        *string               `json:"name"`
		Credentials deploykit.Credentials `json:"credentials"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		member := memberFromContext(r.Context())
		if !deploykit.CanChangeConnections(member) {
			writeError(w, r, logger, errChangeConnections)
			return
		}
		id, err := deploykit.ParseID[deploykit.Connection](r.PathValue("connection"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxConnectionBodyBytes)
		req, err := decode[request](w, r)
		if err != nil {
			writeError(w, r, logger, deploykit.Errorf(deploykit.EINVALID, "Invalid JSON body."))
			return
		}

		conn, err := clouds.UpdateConnection(r.Context(), member.OrganizationID, id, deploykit.ConnectionUpdate{Name: req.Name, Credentials: req.Credentials})
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusOK, conn); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleConnectionDelete(logger *slog.Logger, connections deploykit.ConnectionService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		member := memberFromContext(r.Context())
		if !deploykit.CanChangeConnections(member) {
			writeError(w, r, logger, errChangeConnections)
			return
		}
		id, err := deploykit.ParseID[deploykit.Connection](r.PathValue("connection"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := connections.DeleteConnection(r.Context(), member.OrganizationID, id); err != nil {
			writeError(w, r, logger, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
