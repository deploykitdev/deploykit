package hetzner

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/deploykitdev/deploykit"
)

// apiError is a refusal from Hetzner that deploykit has no code for.
type apiError struct {
	Method  string
	Path    string
	Status  int
	Code    string
	Message string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("hetzner: %s %s: %d %s: %s", e.Method, e.Path, e.Status, e.Code, e.Message)
}

// responseError turns a refusal into a deploykit error where a caller can
// act on it, and an *apiError otherwise.
func responseError(method, path string, resp *http.Response, body []byte) error {
	var r struct {
		Error errorBody `json:"error"`
	}
	_ = json.Unmarshal(body, &r) // a body that isn't Hetzner's leaves the code empty

	e := r.Error
	switch {
	case e.Code == "unauthorized":
		return deploykit.Errorf(deploykit.EINVALID, "Hetzner refused this token.")
	case e.Code == "forbidden":
		return deploykit.Errorf(deploykit.EFORBIDDEN, "Hetzner didn't allow this token to do that. Make one that can read and write.")
	case e.Code == "uniqueness_error" && e.about("name"):
		return deploykit.Errorf(deploykit.ECONFLICT, "The Hetzner project already has a server with this name.")
	case e.Code == "resource_unavailable", e.Code == "placement_error":
		return deploykit.Errorf(deploykit.ECONFLICT, "Hetzner has no capacity for this size in this region right now.")
	case e.Code == "resource_limit_exceeded":
		return deploykit.Errorf(deploykit.ECONFLICT, "The Hetzner project has reached one of its limits.")
	case e.Code == "protected":
		return deploykit.Errorf(deploykit.ECONFLICT, "Hetzner protects this server. Turn off its protection in the Hetzner Console first.")
	case e.Code == "rate_limit_exceeded", resp.StatusCode == http.StatusTooManyRequests:
		return deploykit.TooManyRequests(retryAfter(resp.Header, time.Now()))
	}
	err := &apiError{Method: method, Path: path, Status: resp.StatusCode, Code: e.Code, Message: e.Message}
	// Hetzner's API reference documents these 4xx codes as passing: the
	// resource changed mid-request, another action is running on it, or
	// maintenance. Any other 4xx is answered the same if asked again, so
	// the worker fails the server at once.
	if slices.Contains([]string{"conflict", "locked", "maintenance"}, e.Code) {
		return err
	}
	if resp.StatusCode >= 400 && resp.StatusCode < 500 {
		return fmt.Errorf("%w %w", errRefused, err)
	}
	return err
}

var errRefused = deploykit.Errorf(deploykit.EINVALID, "Hetzner refused the request.")

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details struct {
		Fields []struct {
			Name string `json:"name"`
		} `json:"fields"`
	} `json:"details"`
}

// about reports whether the error is about field, or names no field.
func (e *errorBody) about(field string) bool {
	if len(e.Details.Fields) == 0 {
		return true
	}
	for _, f := range e.Details.Fields {
		if f.Name == field {
			return true
		}
	}
	return false
}

// retryAfter returns how long until Hetzner allows another request.
// RateLimit-Reset is when the whole limit has refilled, up to an hour
// away, but it refills one request at a time, every hour divided by
// RateLimit-Limit, so that is the wait, if the reset isn't sooner.
func retryAfter(h http.Header, now time.Time) time.Duration {
	wait := time.Second
	if limit, err := strconv.Atoi(h.Get("RateLimit-Limit")); err == nil && limit > 0 {
		wait = time.Hour / time.Duration(limit)
	}
	if reset, err := strconv.ParseInt(h.Get("RateLimit-Reset"), 10, 64); err == nil {
		wait = min(wait, time.Unix(reset, 0).Sub(now))
	}
	return max(wait, 0)
}
