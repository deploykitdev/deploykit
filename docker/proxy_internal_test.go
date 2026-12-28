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
	const hashOnEveryServer = "ab5103ea1d7d8a5e"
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
