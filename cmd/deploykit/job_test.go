package main

import (
	"context"
	"net/http"
	"testing"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/sqlite"
)

type jobBody struct {
	deploykit.Job
	Output     string `json:"output"`
	NextOffset int64  `json:"nextOffset"`
}

func TestJobRoutes(t *testing.T) {
	t.Parallel()

	o := startOrganization(t)
	ctx := context.Background()
	server := &deploykit.Server{Name: "db-1", Status: deploykit.ServerReady}
	if err := sqlite.NewServerService(o.db).CreateServer(ctx, o.org.ID, server); err != nil {
		t.Fatal(err)
	}
	jobs := sqlite.NewJobService(o.db)
	create := func(kind deploykit.JobKind) *deploykit.Job {
		job := &deploykit.Job{ServerID: server.ID, Kind: kind, Argv: []string{"true"}}
		if err := jobs.CreateJob(ctx, o.org.ID, job); err != nil {
			t.Fatal(err)
		}
		return job
	}
	updates, plain := create(deploykit.JobUpdates), create("")
	member := mustLogIn(t, o.url, "cy@example.com", password)
	base := o.url + "/api/organizations/" + o.org.ID.String()
	list := base + "/servers/" + server.ID.String() + "/jobs"
	view := base + "/jobs/" + updates.ID.String()

	t.Run("Index", func(t *testing.T) {
		for query, want := range map[string][]deploykit.JobID{
			"":                      {plain.ID, updates.ID},
			"?limit=1":              {plain.ID},
			"?kind=updates&limit=1": {updates.ID},
			"?kind=other":           {},
		} {
			var got struct {
				Jobs []*deploykit.Job `json:"jobs"`
				N    int              `json:"n"`
			}
			mustDecode(t, mustDo(t, member, http.MethodGet, list+query, ""), &got)
			if got.Jobs == nil || len(got.Jobs) != len(want) {
				t.Fatalf("%q: %d jobs, want %d", query, len(got.Jobs), len(want))
			}
			for i, id := range want {
				if got.Jobs[i].ID != id {
					t.Errorf("%q: job %d is %s, want %s", query, i, got.Jobs[i].ID, id)
				}
			}
		}
		for _, limit := range []string{"0", "101", "all"} {
			e := mustError(t, mustDo(t, member, http.MethodGet, list+"?limit="+limit, ""), http.StatusBadRequest, "Check the fields below.")
			mustFieldErrors(t, e, map[string][]string{"limit": {deploykit.FieldInvalid}})
		}
	})

	t.Run("ViewFollowsTheOutputWithoutCuttingALetter", func(t *testing.T) {
		if err := jobs.AppendJobOutput(ctx, o.org.ID, updates.ID, 0, []byte("ol\xc3")); err != nil {
			t.Fatal(err)
		}
		var got jobBody
		mustDecode(t, mustDo(t, member, http.MethodGet, view, ""), &got)
		if got.ID != updates.ID || got.Output != "ol" || got.NextOffset != 2 {
			t.Fatalf("got %q up to %d, want the half letter left for later", got.Output, got.NextOffset)
		}
		if err := jobs.AppendJobOutput(ctx, o.org.ID, updates.ID, 3, []byte("\xa9\xc3")); err != nil {
			t.Fatal(err)
		}
		done := deploykit.JobSucceeded
		if _, err := jobs.UpdateJob(ctx, o.org.ID, updates.ID, deploykit.JobUpdate{State: &done}); err != nil {
			t.Fatal(err)
		}
		mustDecode(t, mustDo(t, member, http.MethodGet, view+"?offset=2", ""), &got)
		if got.State != done || got.Output != "é�" || got.NextOffset != 5 {
			t.Fatalf("got %s %q up to %d, want all of an ended job's output", got.State, got.Output, got.NextOffset)
		}
		e := mustError(t, mustDo(t, member, http.MethodGet, view+"?offset=-1", ""), http.StatusBadRequest, "Check the fields below.")
		mustFieldErrors(t, e, map[string][]string{"offset": {deploykit.FieldInvalid}})
	})

	t.Run("ErrNotFoundInAnotherOrganization", func(t *testing.T) {
		outsider := mustLogIn(t, o.url, "eve@example.com", password)
		theirs := o.url + "/api/organizations/" + o.outsider.OrganizationID.String()
		mustError(t, mustDo(t, outsider, http.MethodGet, theirs+"/servers/"+server.ID.String()+"/jobs", ""), http.StatusNotFound, "Server not found.")
		mustError(t, mustDo(t, outsider, http.MethodGet, theirs+"/jobs/"+updates.ID.String(), ""), http.StatusNotFound, "Job not found.")
		for method, path := range map[string]string{http.MethodGet: "/upkeep", http.MethodPost: "/reboot"} {
			mustError(t, mustDo(t, outsider, method, theirs+"/servers/"+server.ID.String()+path, ""), http.StatusNotFound, "Server not found.")
		}
	})

	t.Run("ErrNotConnected", func(t *testing.T) {
		admin := mustLogIn(t, o.url, "ana@example.com", password)
		at := base + "/servers/" + server.ID.String()
		mustError(t, mustDo(t, member, http.MethodGet, at+"/upkeep", ""), http.StatusConflict, "The server's agent isn't connected.")
		mustError(t, mustDo(t, admin, http.MethodPost, at+"/updates", ""), http.StatusConflict, "The server's agent isn't connected.")
		mustError(t, mustDo(t, admin, http.MethodPost, at+"/reboot", ""), http.StatusConflict, "The server's agent isn't connected.")
	})
}
