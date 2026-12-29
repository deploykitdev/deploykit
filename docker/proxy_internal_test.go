package docker

import (
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/moby/moby/api/types/network"
)

func TestProxy_AnAgentUpgradeAloneDoesNotReplaceIt(t *testing.T) {
	t.Parallel()
	const hashOnEveryServer = "8f6c0e7dc3ad0db2"
	if hash := NewProxy(NewEngine(DefaultHost, t.TempDir())).hash(); hash != hashOnEveryServer {
		t.Errorf("hash=%s, want %s: a new hash replaces the proxy on every server, which cuts its connections", hash, hashOnEveryServer)
	}
}

func TestProxy_CreateProxy_WithoutIPv6(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var asked []bool
	d := newFakeDocker(t, map[string]http.HandlerFunc{
		"GET /networks/{name}": refuses(http.StatusNotFound, "no such network"),
		"POST /networks/create": func(w http.ResponseWriter, r *http.Request) {
			var req network.CreateRequest
			json.NewDecoder(r.Body).Decode(&req)
			withIPv6 := req.EnableIPv6 != nil && *req.EnableIPv6
			mu.Lock()
			asked = append(asked, withIPv6)
			mu.Unlock()
			if withIPv6 {
				refuses(http.StatusInternalServerError, "Cannot read IPv6 setup for bridge")(w, r)
				return
			}
			answers(http.StatusCreated, network.CreateResponse{ID: "n1"})(w, r)
		},
		"GET /info":               answers(http.StatusOK, map[string]string{"KernelVersion": "5.10.0-34-amd64"}),
		"POST /volumes/create":    answers(http.StatusCreated, map[string]string{"Name": "v"}),
		"POST /containers/create": answers(http.StatusCreated, map[string]string{"Id": "c1"}),
	})
	if err := NewProxy(d.Engine).CreateProxy(t.Context()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 2 || !asked[0] || asked[1] {
		t.Errorf("networks asked for with IPv6: %v", asked)
	}
}

func TestCanMigrateRequests(t *testing.T) {
	t.Parallel()
	for version, want := range map[string]bool{
		"5.10.0-34-amd64":  false,
		"5.14.0-503.el9":   true,
		"6.18.44-fc-v5796": true,
		"4.18.0-553.el8":   false,
		"no number":        false,
	} {
		if got := canMigrateRequests(version); got != want {
			t.Errorf("%s: %t", version, got)
		}
	}
}
