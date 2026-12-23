package http

import (
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/deploykitdev/deploykit"
)

func handleServerMetricsView(logger *slog.Logger, agents deploykit.AgentService, metrics deploykit.MetricService) http.Handler {
	type response struct {
		StepSeconds        float64                    `json:"stepSeconds"`
		ClockOffsetSeconds *float64                   `json:"clockOffsetSeconds,omitempty"`
		Metrics            []*deploykit.ServerMetrics `json:"metrics"`
	}
	live := func(r *http.Request, id deploykit.ServerID) (*response, error) {
		var after time.Time
		if q := r.URL.Query(); q.Has("after") {
			var v deploykit.Invalid
			after = parseMetricTime(&v, q, "after")
			if err := v.Err(); err != nil {
				return nil, err
			}
		}
		live, err := agents.LiveMetrics(r.Context(), memberFromContext(r.Context()).OrganizationID, id, after)
		if err != nil {
			return nil, err
		}
		offset := live.ClockOffset.Round(time.Second).Seconds()
		return &response{StepSeconds: deploykit.MetricSampleInterval.Seconds(), ClockOffsetSeconds: &offset, Metrics: live.Samples}, nil
	}
	history := func(r *http.Request, id deploykit.ServerID) (*response, error) {
		filter, err := parseMetricRange(r.URL.Query(), time.Now())
		if err != nil {
			return nil, err
		}
		found, err := metrics.FindMetrics(r.Context(), memberFromContext(r.Context()).OrganizationID, id, filter)
		if err != nil {
			return nil, err
		}
		return &response{StepSeconds: filter.Step.Seconds(), Metrics: found}, nil
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := deploykit.ParseID[deploykit.Server](r.PathValue("server"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		view, write := live, encode[*response]
		if q := r.URL.Query(); q.Has("from") || q.Has("to") {
			view, write = history, encodeGzipped[*response]
		}
		resp, err := view(r, id)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if resp.Metrics == nil {
			resp.Metrics = []*deploykit.ServerMetrics{}
		}
		if err := write(w, r, http.StatusOK, resp); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func parseMetricRange(q url.Values, now time.Time) (deploykit.MetricFilter, error) {
	var v deploykit.Invalid
	from, to := parseMetricTime(&v, q, "from"), now
	if q.Has("to") {
		to = parseMetricTime(&v, q, "to")
	}
	if err := v.Err(); err != nil {
		return deploykit.MetricFilter{}, err
	}
	if !to.After(from) {
		v.Add("to", deploykit.FieldInvalid, "Choose an end after the start.")
		return deploykit.MetricFilter{}, v.Err()
	}
	return deploykit.MetricFilter{From: from, To: to, Step: deploykit.MetricStep(from, to, now)}, nil
}

func parseMetricTime(v *deploykit.Invalid, q url.Values, field string) time.Time {
	t, err := time.Parse(time.RFC3339, q.Get(field))
	if err != nil {
		v.Add(field, deploykit.FieldInvalid, "Use a time such as 2026-12-22T09:30:00Z.")
	}
	return t
}
