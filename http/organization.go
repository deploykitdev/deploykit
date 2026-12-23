package http

import (
	"log/slog"
	"net/http"

	"github.com/deploykitdev/deploykit"
)

type organizationResponse struct {
	*deploykit.Organization
	Role deploykit.Role `json:"role"`
}

func handleOrganizationIndex(logger *slog.Logger, organizations deploykit.OrganizationService) http.Handler {
	type response struct {
		Organizations []*deploykit.Organization `json:"organizations"`
		N             int                       `json:"n"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list, n, err := organizations.FindOrganizations(r.Context(), userFromContext(r.Context()).ID, deploykit.OrganizationFilter{})
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if list == nil {
			list = []*deploykit.Organization{} // [] in JSON, never null
		}
		if err := encode(w, r, http.StatusOK, response{Organizations: list, N: n}); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleOrganizationCreate(logger *slog.Logger, organizations deploykit.OrganizationService) http.Handler {
	type request struct {
		Name string `json:"name"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxLoginBodyBytes)
		req, err := decode[request](w, r)
		if err != nil {
			writeError(w, r, logger, deploykit.Errorf(deploykit.EINVALID, "Invalid JSON body."))
			return
		}

		org := &deploykit.Organization{Name: req.Name, Type: deploykit.OrganizationShared}
		if err := organizations.CreateOrganization(r.Context(), org, userFromContext(r.Context()).ID); err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusCreated, organizationResponse{Organization: org, Role: deploykit.RoleOwner}); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleOrganizationView(logger *slog.Logger, organizations deploykit.OrganizationService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		member := memberFromContext(r.Context())
		org, err := organizations.FindOrganizationByID(r.Context(), member.OrganizationID)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusOK, organizationResponse{Organization: org, Role: member.Role}); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleOrganizationUpdate(logger *slog.Logger, organizations deploykit.OrganizationService) http.Handler {
	type request struct {
		Name *string `json:"name"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		member := memberFromContext(r.Context())
		if !deploykit.CanChangeOrganization(member) {
			writeError(w, r, logger, deploykit.Errorf(deploykit.EFORBIDDEN, "Only owners and admins can change the organization."))
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxLoginBodyBytes)
		req, err := decode[request](w, r)
		if err != nil {
			writeError(w, r, logger, deploykit.Errorf(deploykit.EINVALID, "Invalid JSON body."))
			return
		}

		org, err := organizations.UpdateOrganization(r.Context(), member.OrganizationID, deploykit.OrganizationUpdate{Name: req.Name})
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusOK, organizationResponse{Organization: org, Role: member.Role}); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}
