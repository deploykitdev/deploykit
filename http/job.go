package http

import (
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"unicode/utf8"

	"github.com/deploykitdev/deploykit"
)

const maxJobsListed = 100

func handleServerJobIndex(logger *slog.Logger, servers deploykit.ServerService, jobs deploykit.JobService) http.Handler {
	type response struct {
		Jobs []*deploykit.Job `json:"jobs"`
		N    int              `json:"n"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		orgID := memberFromContext(r.Context()).OrganizationID
		id, err := deploykit.ParseID[deploykit.Server](r.PathValue("server"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		var v deploykit.Invalid
		q := r.URL.Query()
		filter := deploykit.JobFilter{ServerID: &id, Limit: maxJobsListed}
		if q.Has("limit") {
			filter.Limit = parseWholeNumber(&v, q, "limit", 1, maxJobsListed)
		}
		if q.Has("kind") {
			kind := deploykit.JobKind(q.Get("kind"))
			filter.Kind = &kind
		}
		if err := v.Err(); err != nil {
			writeError(w, r, logger, err)
			return
		}
		if _, err := servers.FindServerByID(r.Context(), orgID, id); err != nil {
			writeError(w, r, logger, err)
			return
		}
		found, n, err := jobs.FindJobs(r.Context(), orgID, filter)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if found == nil {
			found = []*deploykit.Job{}
		}
		if err := encode(w, r, http.StatusOK, response{Jobs: found, N: n}); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleJobView(logger *slog.Logger, jobs deploykit.JobService) http.Handler {
	type response struct {
		*deploykit.Job
		Output     string `json:"output"`
		NextOffset int64  `json:"nextOffset"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		orgID := memberFromContext(r.Context()).OrganizationID
		id, err := deploykit.ParseID[deploykit.Job](r.PathValue("job"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		var offset int
		if q := r.URL.Query(); q.Has("offset") {
			var v deploykit.Invalid
			offset = parseWholeNumber(&v, q, "offset", 0, deploykit.MaxJobOutput)
			if err := v.Err(); err != nil {
				writeError(w, r, logger, err)
				return
			}
		}
		job, err := jobs.FindJobByID(r.Context(), orgID, id)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		output, err := jobs.FindJobOutput(r.Context(), orgID, id, int64(offset))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if !job.State.Done() {
			output = wholeRunes(output)
		}
		resp := response{Job: job, Output: string(output), NextOffset: int64(offset + len(output))}
		if err := encodeGzipped(w, r, http.StatusOK, resp); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func wholeRunes(b []byte) []byte {
	for i := len(b) - 1; i >= 0 && i >= len(b)-utf8.UTFMax; i-- {
		if utf8.RuneStart(b[i]) {
			if !utf8.FullRune(b[i:]) {
				return b[:i]
			}
			return b
		}
	}
	return b
}

func parseWholeNumber(v *deploykit.Invalid, q url.Values, field string, least, most int) int {
	n, err := strconv.Atoi(q.Get(field))
	if err != nil || n < least || n > most {
		v.Add(field, deploykit.FieldInvalid, "Use a whole number from {min} to {max}.", deploykit.Params{"min": least, "max": most})
	}
	return n
}
