package http

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/mock"
)

func TestServerUpkeep_UpdatesAndRebootAreAccepted(t *testing.T) {
	t.Parallel()

	orgID, serverID, jobID := deploykit.OrganizationID{1}, deploykit.ServerID{2}, deploykit.JobID{3}
	var asked []string
	ask := func(orgID deploykit.OrganizationID, id deploykit.ServerID) {
		asked = append(asked, orgID.String()+" "+id.String())
	}
	agents := &mock.AgentService{
		InstallUpdatesFn: func(_ context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.Job, error) {
			ask(orgID, id)
			return &deploykit.Job{ID: jobID}, nil
		},
		RebootFn: func(_ context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) error {
			ask(orgID, id)
			return nil
		},
	}
	logger := slog.New(slog.DiscardHandler)
	for _, tt := range []struct {
		name    string
		handler http.Handler
		body    string
	}{
		{"Updates", handleServerUpdatesInstall(logger, agents), jobID.String()},
		{"Reboot", handleServerReboot(logger, agents), ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			asked = nil
			r := httptest.NewRequest(http.MethodPost, "/", nil)
			r.SetPathValue("server", serverID.String())
			r = r.WithContext(newContextWithMember(r.Context(), &deploykit.Member{OrganizationID: orgID, Role: deploykit.RoleAdmin}))
			w := httptest.NewRecorder()
			tt.handler.ServeHTTP(w, r)
			if w.Code != http.StatusAccepted || !strings.Contains(w.Body.String(), tt.body) {
				t.Fatalf("status=%d body=%s, want %d %s", w.Code, w.Body, http.StatusAccepted, tt.body)
			}
			if want := []string{orgID.String() + " " + serverID.String()}; !slices.Equal(asked, want) {
				t.Fatalf("asked=%v, want %v", asked, want)
			}
		})
	}
}
