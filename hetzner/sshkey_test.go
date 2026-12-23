package hetzner_test

import (
	"encoding/json"
	"net/http"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/deploykitdev/deploykit"
)

const (
	rootKey            = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhscHR4f"
	rootKeyFingerprint = "0f:a2:0a:d7:38:3e:65:45:08:6b:63:84:1c:ff:dc:ba"
	noKeysJSON         = `{"ssh_keys": [], "meta": {"pagination": {"page": 1, "per_page": 50, "previous_page": null, "next_page": null, "last_page": 1, "total_entries": 0}}}`
	oneKeyJSON         = `{"ssh_keys": [{"id": 7, "name": "anything", "fingerprint": "` + rootKeyFingerprint + `", "public_key": "` + rootKey + `", "labels": {}, "created": "2026-12-21T09:00:00Z"}], "meta": {"pagination": {"page": 1, "per_page": 50, "previous_page": null, "next_page": null, "last_page": 1, "total_entries": 1}}}`
)

func TestCloud_CreateServer_RootKey(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		lists   []string
		status  int
		body    string
		creates int32
		code    string
	}{
		{"Uploaded", []string{noKeysJSON}, http.StatusCreated, `{"ssh_key": {"id": 7}}`, 1, ""},
		{"AlreadyThere", []string{oneKeyJSON}, 0, "", 0, ""},
		{"UploadedMeanwhile", []string{noKeysJSON, oneKeyJSON}, http.StatusConflict, `{"error": {"code": "uniqueness_error", "message": "SSH key not unique", "details": {"fields": [{"name": "public_key"}]}}}`, 1, ""},
		{"ErrForbidden", []string{noKeysJSON}, http.StatusForbidden, `{"error": {"code": "forbidden", "message": "insufficient permissions", "details": {}}}`, 1, deploykit.EFORBIDDEN},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mux := http.NewServeMux()
			var listed, created, servers atomic.Int32
			mux.HandleFunc("GET /v1/ssh_keys", func(w http.ResponseWriter, r *http.Request) {
				if got := r.URL.Query().Get("fingerprint"); got != rootKeyFingerprint {
					t.Errorf("fingerprint=%q, want %q", got, rootKeyFingerprint)
				}
				writeJSON(w, http.StatusOK, tt.lists[min(int(listed.Add(1)), len(tt.lists))-1])
			})
			mux.HandleFunc("POST /v1/ssh_keys", func(w http.ResponseWriter, r *http.Request) {
				created.Add(1)
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if body["public_key"] != rootKey || body["name"] == "" {
					t.Errorf("body=%v, want the root key, named", body)
				}
				writeJSON(w, tt.status, tt.body)
			})
			mux.HandleFunc("POST /v1/servers", func(w http.ResponseWriter, r *http.Request) {
				servers.Add(1)
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if got, want := body["ssh_keys"], []any{float64(7)}; !reflect.DeepEqual(got, want) {
					t.Errorf("ssh_keys=%v, want %v", got, want)
				}
				writeJSON(w, http.StatusCreated, `{"server": `+serverJSON(42, "initializing")+`, "root_password": null}`)
			})
			_, err := mustConnect(t, mux).CreateServer(t.Context(), deploykit.ServerRequest{ID: serverID, Name: "web-1", Region: "fsn1", Size: "cx23", RootKey: rootKey})
			if code := deploykit.ErrorCode(err); code != tt.code {
				t.Fatalf("code=%q, want %q (%v)", code, tt.code, err)
			}
			if got := created.Load(); got != tt.creates {
				t.Errorf("%d keys uploaded, want %d", got, tt.creates)
			}
			if made := servers.Load() == 1; made != (tt.code == "") {
				t.Errorf("server made=%v with code %q", made, tt.code)
			}
		})
	}
}
