package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestAgentView(t *testing.T) {
	t.Parallel()

	o := startOrganizationWith(t, envOf("DEPLOYKIT_AGENT_URL", "https://deploykit.example.com/"))
	admin := mustLogIn(t, o.url, "ana@example.com", password)

	var agent struct {
		URL     string `json:"url"`
		Version string `json:"version"`
	}
	mustDecode(t, mustDo(t, mustLogIn(t, o.url, "cy@example.com", password), http.MethodGet, o.url+"/api/agent", ""), &agent)
	if agent.URL != "https://deploykit.example.com" || agent.Version != version {
		t.Fatalf("agent=%+v", agent)
	}

	var s serverBody
	mustDecode(t, mustDo(t, admin, http.MethodPost, o.url+"/api/organizations/"+o.org.ID.String()+"/servers", `{"name":"db-1"}`), &s)
	if s.Install == nil || !strings.HasPrefix(s.Install.OneLiner, "curl -fsSL https://deploykit.example.com/agent/v1/install.sh |") {
		t.Fatalf("install=%+v, want the configured URL", s.Install)
	}
}

func TestServe_ErrAgentURL(t *testing.T) {
	t.Parallel()
	for _, u := range []string{"deploykit.example.com", "ftp://deploykit.example.com", "https://deploykit.example.com/base", "https://x.example.com/?a=1", "https://x'.example.com"} {
		_, err := serveErr(t, t.TempDir(), noEnv, "--agent-url", u)
		if err == nil || !strings.HasPrefix(err.Error(), "--agent-url:") {
			t.Fatalf("%s: err=%v", u, err)
		}
	}
}
