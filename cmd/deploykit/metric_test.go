package main

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/sqlite"
)

type metricsBody struct {
	StepSeconds        float64                    `json:"stepSeconds"`
	ClockOffsetSeconds *float64                   `json:"clockOffsetSeconds"`
	Metrics            []*deploykit.ServerMetrics `json:"metrics"`
}

func TestServerMetricsView(t *testing.T) {
	t.Parallel()

	o := startOrganizationWith(t, noEnv)
	ctx := context.Background()
	server := &deploykit.Server{Name: "db-1", Status: deploykit.ServerReady}
	if err := sqlite.NewServerService(o.db).CreateServer(ctx, o.org.ID, server); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Minute)
	minute := func(at time.Time) *deploykit.ServerMetrics {
		return &deploykit.ServerMetrics{Time: at, Samples: 30, Cores: 2, CPU: 0.25, CPUPeak: 0.5}
	}
	if err := sqlite.NewMetricService(o.db).CreateMetricMinutes(ctx, o.org.ID, server.ID, []*deploykit.ServerMetrics{
		minute(now.Add(-30 * time.Hour)), minute(now.Add(-2 * time.Minute)), minute(now.Add(-time.Minute)),
	}); err != nil {
		t.Fatal(err)
	}
	member := mustLogIn(t, o.url, "cy@example.com", password)
	metrics := o.url + "/api/organizations/" + o.org.ID.String() + "/servers/" + server.ID.String() + "/metrics"
	at := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339) }

	t.Run("Minutes", func(t *testing.T) {
		var got metricsBody
		resp := mustDo(t, member, http.MethodGet, metrics+"?from="+at(-time.Hour), "")
		if !resp.Uncompressed {
			t.Error("the history didn't come compressed")
		}
		mustDecode(t, resp, &got)
		if got.StepSeconds != 60 || got.ClockOffsetSeconds != nil || len(got.Metrics) != 2 || !got.Metrics[0].Time.Equal(now.Add(-2*time.Minute)) || got.Metrics[0].CPU != 0.25 {
			t.Fatalf("got %+v, want the hour's 2 minutes", got)
		}
	})

	t.Run("HoursOverADay", func(t *testing.T) {
		var got metricsBody
		mustDecode(t, mustDo(t, member, http.MethodGet, metrics+"?from="+at(-31*time.Hour)+"&to="+at(-time.Hour), ""), &got)
		if got.StepSeconds != 3600 || len(got.Metrics) != 1 || !got.Metrics[0].Time.Equal(now.Add(-30*time.Hour).Truncate(time.Hour)) {
			t.Fatalf("got %+v, want 1 hour", got)
		}
	})

	t.Run("NoneIsAnEmptyList", func(t *testing.T) {
		var got metricsBody
		mustDecode(t, mustDo(t, member, http.MethodGet, metrics+"?from="+at(-20*time.Hour)+"&to="+at(-19*time.Hour), ""), &got)
		if got.Metrics == nil || len(got.Metrics) != 0 {
			t.Fatalf("metrics=%v, want []", got.Metrics)
		}
	})

	t.Run("ErrNotConnected", func(t *testing.T) {
		mustError(t, mustDo(t, member, http.MethodGet, metrics, ""), http.StatusConflict, "The server's agent isn't connected.")
	})

	t.Run("ErrRange", func(t *testing.T) {
		for query, field := range map[string]string{
			"?from=yesterday": "from",
			"?after=earlier":  "after",
			"?to=" + at(0):    "from",
			"?from=" + at(0) + "&to=" + at(-time.Minute): "to",
		} {
			e := mustError(t, mustDo(t, member, http.MethodGet, metrics+query, ""), http.StatusBadRequest, "Check the fields below.")
			mustFieldErrors(t, e, map[string][]string{field: {string(deploykit.FieldInvalid)}})
		}
	})

	t.Run("ErrServerNotFound", func(t *testing.T) {
		outsider := mustLogIn(t, o.url, "eve@example.com", password)
		theirs := o.url + "/api/organizations/" + o.outsider.OrganizationID.String() + "/servers/" + server.ID.String() + "/metrics"
		for _, query := range []string{"", "?from=" + at(-time.Hour)} {
			mustError(t, mustDo(t, outsider, http.MethodGet, theirs+query, ""), http.StatusNotFound, "Server not found.")
		}
	})
}
