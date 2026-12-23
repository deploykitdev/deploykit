package hetzner_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
)

var serverID = func() deploykit.ServerID {
	id, err := deploykit.ParseID[deploykit.Server]("srv_01m9v8b92xe71atb8rm422yxhq")
	if err != nil {
		panic(err)
	}
	return id
}()

const noServersJSON = `{"servers": [], "meta": {"pagination": {"page": 1, "per_page": 50, "previous_page": null, "next_page": null, "last_page": 1, "total_entries": 0}}}`

// serverJSON returns a server as the API sends it, trimmed of what the
// adapter doesn't read.
func serverJSON(id int, status string) string {
	return `{
      "id": ` + strconv.Itoa(id) + `, "name": "web-1", "status": "` + status + `", "created": "2026-12-21T09:00:00Z",
      "public_net": {
        "ipv4": {"ip": "203.0.113.10", "blocked": false, "dns_ptr": "static.10.113.0.203.clients.your-server.de"},
        "ipv6": {"ip": "2001:db8:1234:5678::/64", "blocked": false, "dns_ptr": []},
        "floating_ips": [], "firewalls": []
      },
      "private_net": [],
      "server_type": {"id": 114, "name": "cx23", "cores": 2, "memory": 4, "disk": 40, "architecture": "x86"},
      "location": {"id": 1, "name": "fsn1", "description": "Falkenstein DC Park 1", "country": "DE", "city": "Falkenstein", "network_zone": "eu-central"},
      "image": {"id": 161547269, "type": "system", "status": "available", "name": "ubuntu-24.04", "os_flavor": "ubuntu", "os_version": "24.04", "architecture": "x86"},
      "labels": {"deploykit.dev/server": "srv_01m9v8b92xe71atb8rm422yxhq"},
      "locked": false, "protection": {"delete": false, "rebuild": false}
    }`
}

func serversJSON(servers ...string) string {
	return `{"servers": [` + strings.Join(servers, ",") + `], "meta": {"pagination": {"page": 1, "per_page": 50, "previous_page": null, "next_page": null, "last_page": 1, "total_entries": ` + strconv.Itoa(len(servers)) + `}}}`
}

func handleFind(t *testing.T, mux *http.ServeMux, body string) {
	mux.HandleFunc("GET /v1/servers", func(w http.ResponseWriter, r *http.Request) {
		if got, want := r.URL.Query().Get("label_selector"), "deploykit.dev/server==srv_01m9v8b92xe71atb8rm422yxhq"; got != want {
			t.Errorf("label_selector=%q, want %q", got, want)
		}
		writeJSON(w, http.StatusOK, body)
	})
}

func TestCloud_CreateServer(t *testing.T) {
	t.Parallel()
	req := deploykit.ServerRequest{ID: serverID, Name: "web-1", Region: "fsn1", Size: "cx23"}

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		mux := http.NewServeMux()
		handleFind(t, mux, noServersJSON)
		mux.HandleFunc("POST /v1/servers", func(w http.ResponseWriter, r *http.Request) {
			if got, want := r.Header.Get("Content-Type"), "application/json"; got != want {
				t.Errorf("Content-Type=%q, want %q", got, want)
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			want := map[string]any{
				"name":               "web-1",
				"server_type":        "cx23",
				"location":           "fsn1",
				"image":              "ubuntu-26.04",
				"start_after_create": true,
				"labels":             map[string]any{"deploykit.dev/server": "srv_01m9v8b92xe71atb8rm422yxhq"},
			}
			if !reflect.DeepEqual(body, want) {
				t.Errorf("body=%v, want %v", body, want)
			}
			writeJSON(w, http.StatusCreated, `{
			  "server": `+serverJSON(42, "initializing")+`,
			  "action": {"id": 1, "command": "create_server", "status": "running", "progress": 0, "started": "2026-12-21T09:00:00Z", "finished": null, "resources": [{"id": 42, "type": "server"}], "error": null},
			  "next_actions": [{"id": 2, "command": "start_server", "status": "running", "progress": 0, "started": "2026-12-21T09:00:00Z", "finished": null, "resources": [{"id": 42, "type": "server"}], "error": null}],
			  "root_password": "YItygq1v3GYjjMomLaKc"
			}`)
		})

		cs, err := mustConnect(t, mux).CreateServer(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		want := deploykit.CloudServer{
			CloudID: "42",
			Running: false,
			IPv4:    netip.MustParseAddr("203.0.113.10"),
			IPv6:    netip.MustParseAddr("2001:db8:1234:5678::1"),
		}
		if *cs != want {
			t.Fatalf("server=%+v, want %+v", *cs, want)
		}
	})

	t.Run("UserData", func(t *testing.T) {
		t.Parallel()
		mux := http.NewServeMux()
		handleFind(t, mux, noServersJSON)
		mux.HandleFunc("POST /v1/servers", func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if got, want := body["user_data"], "#cloud-config\nruncmd: []\n"; got != want {
				t.Errorf("user_data=%q, want %q", got, want)
			}
			writeJSON(w, http.StatusCreated, `{"server": `+serverJSON(42, "initializing")+`, "root_password": null}`)
		})
		req := req
		req.UserData = "#cloud-config\nruncmd: []\n"
		if _, err := mustConnect(t, mux).CreateServer(t.Context(), req); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("NoAddresses", func(t *testing.T) {
		t.Parallel()
		mux := http.NewServeMux()
		handleFind(t, mux, noServersJSON)
		mux.HandleFunc("POST /v1/servers", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusCreated, `{"server": {"id": 42, "status": "initializing", "public_net": {"ipv4": null, "ipv6": null}}, "root_password": null}`)
		})
		cs, err := mustConnect(t, mux).CreateServer(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		if cs.IPv4.IsValid() || cs.IPv6.IsValid() {
			t.Fatalf("IPv4=%v IPv6=%v, want zero", cs.IPv4, cs.IPv6)
		}
	})
}

func TestCloud_CreateServer_Refused(t *testing.T) {
	t.Parallel()
	req := deploykit.ServerRequest{ID: serverID, Name: "web-1", Region: "fsn1", Size: "cx23"}

	for _, tt := range []struct {
		status  int
		body    string
		code    string
		message string
	}{
		{http.StatusUnauthorized, `{"error": {"code": "unauthorized", "message": "unable to authenticate", "details": {}}}`,
			deploykit.EINVALID, "Hetzner refused this token."},
		{http.StatusForbidden, `{"error": {"code": "forbidden", "message": "insufficient permissions", "details": {}}}`,
			deploykit.EFORBIDDEN, "Hetzner didn't allow this token to do that. Make one that can read and write."},
		{http.StatusConflict, `{"error": {"code": "uniqueness_error", "message": "server name is already used", "details": {"fields": [{"name": "name"}]}}}`,
			deploykit.ECONFLICT, "The Hetzner project already has a server with this name."},
		{http.StatusPreconditionFailed, `{"error": {"code": "resource_unavailable", "message": "server type cx23 is unavailable in fsn1", "details": {}}}`,
			deploykit.ECONFLICT, "Hetzner has no capacity for this size in this region right now."},
		{http.StatusUnprocessableEntity, `{"error": {"code": "placement_error", "message": "error during placement", "details": {}}}`,
			deploykit.ECONFLICT, "Hetzner has no capacity for this size in this region right now."},
		{http.StatusForbidden, `{"error": {"code": "resource_limit_exceeded", "message": "server limit exceeded", "details": {"limits": [{"name": "server_limit"}]}}}`,
			deploykit.ECONFLICT, "The Hetzner project has reached one of its limits."},
		{http.StatusLocked, `{"error": {"code": "protected", "message": "server is delete protected", "details": {}}}`,
			deploykit.ECONFLICT, "Hetzner protects this server. Turn off its protection in the Hetzner Console first."},
		{http.StatusConflict, `{"error": {"code": "uniqueness_error", "message": "already used", "details": {"fields": [{"name": "public_key"}]}}}`,
			deploykit.EINVALID, "Hetzner refused the request."},
		{http.StatusUnprocessableEntity, `{"error": {"code": "invalid_input", "message": "invalid input in field 'name'", "details": {"fields": [{"name": "name", "messages": ["is invalid"]}]}}}`,
			deploykit.EINVALID, "Hetzner refused the request."},
		{http.StatusConflict, `{"error": {"code": "conflict", "message": "resource has changed during the request, please retry", "details": {}}}`,
			deploykit.EINTERNAL, "Internal error."},
		{http.StatusLocked, `{"error": {"code": "locked", "message": "server is locked by another action", "details": {}}}`,
			deploykit.EINTERNAL, "Internal error."},
		{http.StatusForbidden, `{"error": {"code": "maintenance", "message": "cannot perform operation due to maintenance", "details": {}}}`,
			deploykit.EINTERNAL, "Internal error."},
		{http.StatusInternalServerError, `{"error": {"code": "server_error", "message": "error within the API backend", "details": {}}}`,
			deploykit.EINTERNAL, "Internal error."},
		{http.StatusBadGateway, `<html>bad gateway</html>`,
			deploykit.EINTERNAL, "Internal error."},
	} {
		name := tt.code + "/" + strconv.Itoa(tt.status)
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			mux := http.NewServeMux()
			handleFind(t, mux, noServersJSON)
			mux.HandleFunc("POST /v1/servers", func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, tt.status, tt.body)
			})
			_, err := mustConnect(t, mux).CreateServer(t.Context(), req)
			if code := deploykit.ErrorCode(err); code != tt.code {
				t.Fatalf("code=%q, want %q (%v)", code, tt.code, err)
			}
			if got := deploykit.ErrorMessage(err); got != tt.message {
				t.Fatalf("message=%q, want %q", got, tt.message)
			}
			if (tt.code == deploykit.EINTERNAL || tt.message == "Hetzner refused the request.") && !strings.Contains(err.Error(), strconv.Itoa(tt.status)) {
				t.Fatalf("err=%q doesn't say what Hetzner answered", err)
			}
		})
	}

	t.Run("ErrTooManyRequests", func(t *testing.T) {
		t.Parallel()
		for _, tt := range []struct {
			name   string
			limit  string
			reset  time.Duration
			lo, hi time.Duration
		}{
			{"OneRefilled", "3600", 30 * time.Minute, time.Second, time.Second},
			{"SlowRefill", "60", 30 * time.Minute, time.Minute, time.Minute},
			{"ResetSooner", "60", 30 * time.Second, 29 * time.Second, 30 * time.Second},
			{"NoHeaders", "", 0, time.Second, time.Second},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				mux := http.NewServeMux()
				handleFind(t, mux, noServersJSON)
				mux.HandleFunc("POST /v1/servers", func(w http.ResponseWriter, r *http.Request) {
					if tt.limit != "" {
						w.Header().Set("RateLimit-Limit", tt.limit)
						w.Header().Set("RateLimit-Remaining", "0")
						w.Header().Set("RateLimit-Reset", strconv.FormatInt(time.Now().Add(tt.reset).Unix(), 10))
					}
					writeJSON(w, http.StatusTooManyRequests, `{"error": {"code": "rate_limit_exceeded", "message": "limit of 3600 requests per hour reached", "details": {}}}`)
				})
				_, err := mustConnect(t, mux).CreateServer(t.Context(), req)
				e, ok := errors.AsType[*deploykit.Error](err)
				if !ok || e.Code != deploykit.ETOOMANYREQUESTS {
					t.Fatalf("err=%v, want %q", err, deploykit.ETOOMANYREQUESTS)
				}
				if e.RetryAfter < tt.lo || e.RetryAfter > tt.hi {
					t.Fatalf("RetryAfter=%v, want from %v to %v", e.RetryAfter, tt.lo, tt.hi)
				}
			})
		}
	})
}

func TestCloud_FindServer(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		mux := http.NewServeMux()
		handleFind(t, mux, serversJSON(serverJSON(42, "running")))
		cs, err := mustConnect(t, mux).FindServer(t.Context(), serverID)
		if err != nil {
			t.Fatal(err)
		}
		if cs.CloudID != "42" || !cs.Running || cs.IPv4 != netip.MustParseAddr("203.0.113.10") || cs.IPv6 != netip.MustParseAddr("2001:db8:1234:5678::1") {
			t.Fatalf("server=%+v", *cs)
		}
	})

	t.Run("ErrNotFound", func(t *testing.T) {
		t.Parallel()
		mux := http.NewServeMux()
		handleFind(t, mux, noServersJSON)
		_, err := mustConnect(t, mux).FindServer(t.Context(), serverID)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q (%v)", code, deploykit.ENOTFOUND, err)
		}
	})

	// The zero ID would select servers whose label is empty.
	t.Run("ErrNotFoundZeroID", func(t *testing.T) {
		t.Parallel()
		_, err := mustConnect(t, http.NewServeMux()).FindServer(t.Context(), deploykit.ServerID{})
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q (%v)", code, deploykit.ENOTFOUND, err)
		}
	})

	t.Run("ErrTwoAcrossPages", func(t *testing.T) {
		t.Parallel()
		mux := http.NewServeMux()
		mux.HandleFunc("GET /v1/servers", func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Query().Get("page") {
			case "1":
				writeJSON(w, http.StatusOK, `{"servers": [`+serverJSON(42, "running")+`], "meta": {"pagination": {"page": 1, "per_page": 50, "previous_page": null, "next_page": 2, "last_page": 2, "total_entries": 2}}}`)
			case "2":
				writeJSON(w, http.StatusOK, `{"servers": [`+serverJSON(43, "running")+`], "meta": {"pagination": {"page": 2, "per_page": 50, "previous_page": 1, "next_page": null, "last_page": 2, "total_entries": 2}}}`)
			}
		})
		_, err := mustConnect(t, mux).FindServer(t.Context(), serverID)
		if code := deploykit.ErrorCode(err); code != deploykit.EINTERNAL {
			t.Fatalf("code=%q, want %q (%v)", code, deploykit.EINTERNAL, err)
		}
	})
}

func TestCloud_DeleteServer(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		mux := http.NewServeMux()
		handleFind(t, mux, serversJSON(serverJSON(42, "running")))
		var deleted atomic.Bool
		mux.HandleFunc("DELETE /v1/servers/42", func(w http.ResponseWriter, r *http.Request) {
			deleted.Store(true)
			writeJSON(w, http.StatusOK, `{"action": {"id": 3, "command": "delete_server", "status": "running", "progress": 0, "started": "2026-12-21T09:30:00Z", "finished": null, "resources": [{"id": 42, "type": "server"}], "error": null}}`)
		})
		if err := mustConnect(t, mux).DeleteServer(t.Context(), serverID); err != nil {
			t.Fatal(err)
		}
		if !deleted.Load() {
			t.Fatal("server 42 wasn't deleted")
		}
	})

	t.Run("ErrNotFound", func(t *testing.T) {
		t.Parallel()
		mux := http.NewServeMux()
		handleFind(t, mux, noServersJSON)
		err := mustConnect(t, mux).DeleteServer(t.Context(), serverID)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q (%v)", code, deploykit.ENOTFOUND, err)
		}
	})

	// Deleted by someone else between the lookup and the delete.
	t.Run("ErrNotFoundOnDelete", func(t *testing.T) {
		t.Parallel()
		mux := http.NewServeMux()
		handleFind(t, mux, serversJSON(serverJSON(42, "running")))
		mux.HandleFunc("DELETE /v1/servers/42", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusNotFound, `{"error": {"code": "not_found", "message": "server with ID '42' not found", "details": {}}}`)
		})
		err := mustConnect(t, mux).DeleteServer(t.Context(), serverID)
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q (%v)", code, deploykit.ENOTFOUND, err)
		}
	})
}
