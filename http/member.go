package http

import (
	"log/slog"
	"net/http"

	"github.com/deploykitdev/deploykit"
)

func handleMemberIndex(logger *slog.Logger, members deploykit.MemberService) http.Handler {
	type response struct {
		Members []*deploykit.Member `json:"members"`
		N       int                 `json:"n"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list, n, err := members.FindMembers(r.Context(), memberFromContext(r.Context()).OrganizationID, deploykit.MemberFilter{})
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if list == nil {
			list = []*deploykit.Member{} // [] in JSON, never null
		}
		if err := encode(w, r, http.StatusOK, response{Members: list, N: n}); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleMemberUpdate(logger *slog.Logger, members deploykit.MemberService) http.Handler {
	type request struct {
		Role *deploykit.Role `json:"role"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := deploykit.ParseID[deploykit.Member](r.PathValue("member"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxLoginBodyBytes)
		req, err := decode[request](w, r)
		if err != nil {
			writeError(w, r, logger, deploykit.Errorf(deploykit.EINVALID, "Invalid JSON body."))
			return
		}

		actor := memberFromContext(r.Context())
		member, err := members.UpdateMember(r.Context(), actor.OrganizationID, actor.UserID, id, deploykit.MemberUpdate{Role: req.Role})
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusOK, member); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleMemberDelete(logger *slog.Logger, members deploykit.MemberService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := deploykit.ParseID[deploykit.Member](r.PathValue("member"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		actor := memberFromContext(r.Context())
		if err := members.DeleteMember(r.Context(), actor.OrganizationID, actor.UserID, id); err != nil {
			writeError(w, r, logger, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
