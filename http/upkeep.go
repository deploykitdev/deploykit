package http

import (
	"log/slog"
	"net/http"

	"github.com/deploykitdev/deploykit"
)

var errMaintainServers = deploykit.Errorf(deploykit.EFORBIDDEN, "Only owners and admins can update and reboot servers.")

func handleServerUpkeepView(logger *slog.Logger, agents deploykit.AgentService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := deploykit.ParseID[deploykit.Server](r.PathValue("server"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		upkeep, err := agents.Upkeep(r.Context(), memberFromContext(r.Context()).OrganizationID, id)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusOK, upkeep); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleServerUpdatesInstall(logger *slog.Logger, agents deploykit.AgentService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		member := memberFromContext(r.Context())
		if !deploykit.CanChangeServers(member) {
			writeError(w, r, logger, errMaintainServers)
			return
		}
		id, err := deploykit.ParseID[deploykit.Server](r.PathValue("server"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		job, err := agents.InstallUpdates(r.Context(), member.OrganizationID, id)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusAccepted, job); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleServerReboot(logger *slog.Logger, agents deploykit.AgentService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		member := memberFromContext(r.Context())
		if !deploykit.CanChangeServers(member) {
			writeError(w, r, logger, errMaintainServers)
			return
		}
		id, err := deploykit.ParseID[deploykit.Server](r.PathValue("server"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := agents.Reboot(r.Context(), member.OrganizationID, id); err != nil {
			writeError(w, r, logger, err)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	})
}
