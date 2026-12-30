package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/internal/scripttest"
	"github.com/deploykitdev/deploykit/sqlite"
)

func TestProviderIndex(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name   string
		getenv func(string) string
		want   []string
	}{
		{"Install", noEnv, []string{"hetzner"}},
		{"Dev", multipassEnv(mustFakeMultipass(t)), []string{"hetzner", "multipass"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			o := startOrganizationWith(t, tt.getenv)
			var body struct {
				Providers []deploykit.ProviderInfo `json:"providers"`
			}
			mustDecode(t, mustDo(t, mustLogIn(t, o.url, "cy@example.com", password), http.MethodGet, o.url+"/api/providers", ""), &body)
			var got []string
			for _, p := range body.Providers {
				got = append(got, p.Name)
			}
			if strings.Join(got, ",") != strings.Join(tt.want, ",") {
				t.Fatalf("providers=%v, want %v", got, tt.want)
			}
		})
	}
}

func TestServerLifecycle(t *testing.T) {
	t.Parallel()

	o := startOrganizationWith(t, multipassEnv(mustFakeMultipass(t)))
	admin := mustLogIn(t, o.url, "ana@example.com", password)
	base := o.url + "/api/organizations/" + o.org.ID.String()

	resp := mustDo(t, admin, http.MethodPost, base+"/connections", `{"provider":"multipass","name":" Laptop "}`)
	body := mustBody(t, resp)
	if resp.StatusCode != http.StatusCreated || strings.Contains(body, "credentials") {
		t.Fatalf("status=%d: %s", resp.StatusCode, body)
	}
	conn := mustConnection(t, o, "Laptop")

	var opts deploykit.ServerOptions
	mustDecode(t, mustDo(t, admin, http.MethodGet, base+"/connections/"+conn.ID.String()+"/server-options", ""), &opts)
	if len(opts.Regions) != 1 || opts.Regions[0].ID != "local" || len(opts.Sizes) == 0 {
		t.Fatalf("options=%+v", opts)
	}

	var server serverBody
	resp = mustDo(t, admin, http.MethodPost, base+"/servers", `{"connectionId":"`+conn.ID.String()+`","name":"web-1","region":"local","size":"small"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status=%d: %s", resp.StatusCode, mustBody(t, resp))
	}
	mustDecode(t, resp, &server)
	if server.Status != deploykit.ServerCreating || server.ConnectionID != conn.ID {
		t.Fatalf("server=%+v", server)
	}
	serverURL := base + "/servers/" + server.ID.String()

	server = mustBecomeRunning(t, admin, serverURL)
	if server.CloudID != "srv-"+strings.TrimPrefix(server.ID.String(), "srv_") || server.IPv4.String() != "192.168.64.5" {
		t.Fatalf("server=%+v", server)
	}

	mustError(t, mustDo(t, admin, http.MethodDelete, base+"/connections/"+conn.ID.String(), ""), http.StatusConflict, "Delete the servers made with this connection first.")

	resp = mustDo(t, admin, http.MethodDelete, serverURL, "")
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("status=%d: %s", resp.StatusCode, mustBody(t, resp))
	}
	mustEventually(t, "the server to be gone", func() bool {
		return mustDo(t, admin, http.MethodGet, serverURL, "").StatusCode == http.StatusNotFound
	})

	if resp := mustDo(t, admin, http.MethodDelete, base+"/connections/"+conn.ID.String(), ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status=%d: %s", resp.StatusCode, mustBody(t, resp))
	}
}

// A failed server whose provider can no longer reach it is removed from
// deploykit without a call to the provider, which frees its connection.
func TestServerForget(t *testing.T) {
	t.Parallel()

	o := startOrganizationWith(t, multipassEnv(mustFakeMultipass(t)))
	admin := mustLogIn(t, o.url, "ana@example.com", password)
	base := o.url + "/api/organizations/" + o.org.ID.String()

	mustDo(t, admin, http.MethodPost, base+"/connections", `{"provider":"multipass","name":"Laptop"}`)
	conn := mustConnection(t, o, "Laptop")
	var server serverBody
	mustDecode(t, mustDo(t, admin, http.MethodPost, base+"/servers", `{"connectionId":"`+conn.ID.String()+`","name":"web-1","region":"local","size":"small"}`), &server)
	serverURL := base + "/servers/" + server.ID.String()
	mustBecomeRunning(t, admin, serverURL)

	mustError(t, mustDo(t, admin, http.MethodPost, serverURL+"/forget", ""), http.StatusConflict, "Only a failed server can be removed from deploykit.")

	failed := deploykit.ServerFailed
	if _, err := sqlite.NewServerService(o.db).UpdateServer(context.Background(), o.org.ID, server.ID, deploykit.ServerUpdate{
		Status:  &failed,
		Problem: deploykit.Errorf(deploykit.EINVALID, "Hetzner refused this token."),
	}); err != nil {
		t.Fatal(err)
	}
	if resp := mustDo(t, admin, http.MethodPost, serverURL+"/forget", ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status=%d: %s", resp.StatusCode, mustBody(t, resp))
	}
	mustError(t, mustDo(t, admin, http.MethodGet, serverURL, ""), http.StatusNotFound, "Server not found.")
	if resp := mustDo(t, admin, http.MethodDelete, base+"/connections/"+conn.ID.String(), ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status=%d: %s", resp.StatusCode, mustBody(t, resp))
	}
}

func TestServerCreate(t *testing.T) {
	t.Parallel()

	o := startOrganizationWith(t, multipassEnv(mustFakeMultipass(t)))
	admin := mustLogIn(t, o.url, "ana@example.com", password)
	base := o.url + "/api/organizations/" + o.org.ID.String()
	mustDo(t, admin, http.MethodPost, base+"/connections", `{"provider":"multipass","name":"Laptop"}`)
	conn := mustConnection(t, o, "Laptop")

	t.Run("ErrInvalid", func(t *testing.T) {
		e := mustError(t, mustDo(t, admin, http.MethodPost, base+"/servers", `{"connectionId":"`+conn.ID.String()+`","name":"Web 1","region":"","size":""}`), http.StatusBadRequest, "Check the fields below.")
		mustFieldErrors(t, e, map[string][]string{"name": {deploykit.FieldInvalid}, "region": {deploykit.FieldRequired}, "size": {deploykit.FieldRequired}})
	})

	t.Run("ErrNotOffered", func(t *testing.T) {
		e := mustError(t, mustDo(t, admin, http.MethodPost, base+"/servers", `{"connectionId":"`+conn.ID.String()+`","name":"web-1","region":"fsn1","size":"small"}`), http.StatusBadRequest, "Check the fields below.")
		mustFieldErrors(t, e, map[string][]string{"region": {deploykit.FieldInvalid}})
		e = mustError(t, mustDo(t, admin, http.MethodPost, base+"/servers", `{"connectionId":"`+conn.ID.String()+`","name":"web-1","region":"local","size":"huge"}`), http.StatusBadRequest, "Check the fields below.")
		mustFieldErrors(t, e, map[string][]string{"size": {deploykit.FieldInvalid}})
	})

	t.Run("ErrOtherOrganization", func(t *testing.T) {
		outsider := mustLogIn(t, o.url, "eve@example.com", password)
		mustDo(t, outsider, http.MethodPost, o.url+"/api/organizations/"+o.outsider.OrganizationID.String()+"/connections", `{"provider":"multipass","name":"Eve's"}`)
		eves, _, err := sqlite.NewConnectionService(o.db, nil).FindConnections(context.Background(), o.outsider.OrganizationID, deploykit.ConnectionFilter{})
		if err != nil || len(eves) != 1 {
			t.Fatalf("connections=%v, %v", eves, err)
		}
		resp := mustDo(t, admin, http.MethodPost, base+"/servers", `{"connectionId":"`+eves[0].ID.String()+`","name":"web-1","region":"local","size":"small"}`)
		mustError(t, resp, http.StatusNotFound, "Connection not found.")
		mustError(t, mustDo(t, admin, http.MethodGet, base+"/connections/"+eves[0].ID.String()+"/server-options", ""), http.StatusNotFound, "Connection not found.")
	})

	t.Run("ErrNameTaken", func(t *testing.T) {
		body := `{"connectionId":"` + conn.ID.String() + `","name":"db-1","region":"local","size":"small"}`
		if resp := mustDo(t, admin, http.MethodPost, base+"/servers", body); resp.StatusCode != http.StatusCreated {
			t.Fatalf("status=%d: %s", resp.StatusCode, mustBody(t, resp))
		}
		e := mustError(t, mustDo(t, admin, http.MethodPost, base+"/servers", body), http.StatusConflict, "Another server in this organization has this name.")
		mustFieldErrors(t, e, map[string][]string{"name": {deploykit.FieldTaken}})
	})
}

func TestConnectionCreate_ErrInvalid(t *testing.T) {
	t.Parallel()

	o := startOrganization(t)
	admin := mustLogIn(t, o.url, "ana@example.com", password)
	base := o.url + "/api/organizations/" + o.org.ID.String()

	e := mustError(t, mustDo(t, admin, http.MethodPost, base+"/connections", `{"provider":"hetzner","name":""}`), http.StatusBadRequest, "Check the fields below.")
	mustFieldErrors(t, e, map[string][]string{"name": {deploykit.FieldRequired}, "credentials.token": {deploykit.FieldRequired}})

	// Multipass is off outside the dev loop, so it is as unknown as any.
	e = mustError(t, mustDo(t, admin, http.MethodPost, base+"/connections", `{"provider":"multipass","name":"Laptop"}`), http.StatusBadRequest, "Check the fields below.")
	mustFieldErrors(t, e, map[string][]string{"provider": {deploykit.FieldInvalid}})
}

func TestConnectionUpdate(t *testing.T) {
	t.Parallel()

	o := startOrganizationWith(t, multipassEnv(mustFakeMultipass(t)))
	admin := mustLogIn(t, o.url, "ana@example.com", password)
	connections := o.url + "/api/organizations/" + o.org.ID.String() + "/connections/"
	laptop, hetzner := &deploykit.Connection{Provider: "multipass", Name: "Laptop"}, &deploykit.Connection{Provider: "hetzner", Name: "Hetzner"}
	stored := o.connectionsUnder(t, mustReadKeyFile(t, filepath.Join(o.dataDir, "key")))
	for _, conn := range []*deploykit.Connection{laptop, hetzner} {
		if err := stored.CreateConnection(t.Context(), o.org.ID, conn, deploykit.Credentials{"token": "hunter2"}); err != nil {
			t.Fatal(err)
		}
	}
	mustView := func(resp *http.Response, id deploykit.ConnectionID, provider, name string) {
		t.Helper()
		mustStatus(t, resp, http.StatusOK)
		body := mustBody(t, resp)
		var got deploykit.Connection
		if err := json.Unmarshal([]byte(body), &got); err != nil {
			t.Fatal(err)
		}
		if got.ID != id || got.Provider != provider || got.Name != name {
			t.Fatalf("connection=%+v, want %s named %s", got, provider, name)
		}
		if strings.Contains(body, "credentials") || strings.Contains(body, "hunter2") {
			t.Fatalf("the answer holds credentials: %s", body)
		}
	}

	mustView(mustDo(t, admin, http.MethodPatch, connections+laptop.ID.String(), `{"name":" Desktop "}`), laptop.ID, "multipass", "Desktop")
	mustView(mustDo(t, admin, http.MethodGet, connections+laptop.ID.String(), ""), laptop.ID, "multipass", "Desktop")
	mustView(mustDo(t, admin, http.MethodGet, connections+hetzner.ID.String(), ""), hetzner.ID, "hetzner", "Hetzner")

	e := mustError(t, mustDo(t, admin, http.MethodPatch, connections+laptop.ID.String(), `{"name":""}`), http.StatusBadRequest, "Check the fields below.")
	mustFieldErrors(t, e, map[string][]string{"name": {deploykit.FieldRequired}})

	eve := mustLogIn(t, o.url, "eve@example.com", password)
	evesURL := o.url + "/api/organizations/" + o.outsider.OrganizationID.String() + "/connections/" + laptop.ID.String()
	for method, body := range map[string]string{http.MethodGet: "", http.MethodPatch: `{"name":"Mine"}`, http.MethodDelete: ""} {
		mustError(t, mustDo(t, eve, method, evesURL, body), http.StatusNotFound, "Connection not found.")
	}
	mustView(mustDo(t, admin, http.MethodGet, connections+laptop.ID.String(), ""), laptop.ID, "multipass", "Desktop")
}

type serverBody struct {
	deploykit.Server
	Connected bool                    `json:"connected"`
	Carriers  []carrierBody           `json:"carriers"`
	Problem   *apiError               `json:"problem"`
	Install   *deploykit.AgentInstall `json:"install"`
}

type carrierBody struct {
	Carrier   deploykit.Carrier `json:"carrier"`
	Available bool              `json:"available"`
	Problem   *apiError         `json:"problem"`
}

func mustBecomeRunning(tb testing.TB, client *http.Client, url string) serverBody {
	tb.Helper()
	var s serverBody
	mustEventually(tb, "the server to be running", func() bool {
		s = serverBody{}
		mustDecode(tb, mustDo(tb, client, http.MethodGet, url, ""), &s)
		if s.Status == deploykit.ServerFailed {
			tb.Fatalf("server failed: %+v", s)
		}
		return s.Status == deploykit.ServerRunning
	})
	return s
}

func mustConnection(tb testing.TB, o *organization, name string) *deploykit.Connection {
	tb.Helper()
	// Listing needs no credentials, so no sealer.
	list, _, err := sqlite.NewConnectionService(o.db, nil).FindConnections(context.Background(), o.org.ID, deploykit.ConnectionFilter{})
	if err != nil {
		tb.Fatal(err)
	}
	for _, c := range list {
		if c.Name == name {
			return c
		}
	}
	tb.Fatalf("no connection named %q in %v", name, list)
	return nil
}

func (o *organization) connectionsUnder(tb testing.TB, key deploykit.Key) *sqlite.ConnectionService {
	tb.Helper()
	sealer, err := deploykit.NewSealer(deploykit.Keyring{Current: key}, "connection credentials")
	if err != nil {
		tb.Fatal(err)
	}
	return sqlite.NewConnectionService(o.db, sealer)
}

func multipassEnv(path string) func(string) string {
	return func(key string) string {
		if key == "DEPLOYKIT_DEV_MULTIPASS" {
			return path
		}
		return ""
	}
}

func mustFakeMultipass(tb testing.TB) string {
	tb.Helper()
	dir := tb.TempDir()
	state := filepath.Join(dir, "instances")
	if err := os.Mkdir(state, 0o700); err != nil {
		tb.Fatal(err)
	}
	path := filepath.Join(dir, "multipass")
	script := `#!/bin/sh
STATE='` + state + `'
case "$1" in
version)
	echo '{"multipass": "1.16.1+mac", "multipassd": "1.16.1+mac"}' ;;
launch)
	name=""
	while [ $# -gt 0 ]; do
		[ "$1" = "--name" ] && name="$2"
		shift
	done
	if [ -e "$STATE/$name" ]; then
		echo "launch failed: instance \"$name\" already exists" >&2
		exit 2
	fi
	touch "$STATE/$name" ;;
info)
	if [ ! -e "$STATE/$2" ]; then
		printf 'info failed: The following errors occurred:\ninstance "%s" does not exist\n' "$2" >&2
		exit 2
	fi
	printf '{"errors": [], "info": {"%s": {"state": "Running", "ipv4": ["192.168.64.5"]}}}\n' "$2" ;;
delete)
	if [ ! -e "$STATE/$3" ]; then
		printf 'delete failed: The following errors occurred:\ninstance "%s" does not exist\n' "$3" >&2
		exit 2
	fi
	rm "$STATE/$3" ;;
*)
	echo "unexpected: $*" >&2
	exit 1 ;;
esac
`
	scripttest.MustWrite(tb, path, script)
	return path
}

func TestServerBring(t *testing.T) {
	t.Parallel()

	o := startOrganization(t)
	admin := mustLogIn(t, o.url, "ana@example.com", password)
	member := mustLogIn(t, o.url, "cy@example.com", password)
	base := o.url + "/api/organizations/" + o.org.ID.String()

	t.Run("OK", func(t *testing.T) {
		resp := mustDo(t, admin, http.MethodPost, base+"/servers", `{"name":"db-1","address":"192.0.2.10","listenPort":8722}`)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("status=%d: %s", resp.StatusCode, mustBody(t, resp))
		}
		var created serverBody
		mustDecode(t, resp, &created)
		if created.Status != deploykit.ServerRunning || !created.ConnectionID.IsZero() || created.Connected {
			t.Fatalf("server=%+v, want running, brought and not connected", created)
		}
		if created.IPv4 != netip.MustParseAddr("192.0.2.10") || created.SSHPort != 22 || created.ListenPort != 8722 || created.JoinExpiresAt.IsZero() {
			t.Fatalf("IPv4=%v SSHPort=%d ListenPort=%d JoinExpiresAt=%v", created.IPv4, created.SSHPort, created.ListenPort, created.JoinExpiresAt)
		}
		if created.Carriers == nil {
			t.Fatal("carriers missing, want an empty list")
		}
		in := created.Install
		if in == nil || in.Join == "" || !strings.HasPrefix(in.CloudInit, "#cloud-config\n") || in.OfflineOneLiner == "" {
			t.Fatalf("install=%+v", in)
		}
		if !strings.HasPrefix(in.OneLiner, "curl -fsSL "+o.url+"/agent/v1/install.sh | sudo sh -s -- --join '"+in.Join+"'") {
			t.Fatalf("oneLiner=%q", in.OneLiner)
		}
		serverURL := base + "/servers/" + created.ID.String()

		for _, client := range []*http.Client{admin, member} {
			body := mustBody(t, mustDo(t, client, http.MethodGet, serverURL, ""))
			if strings.Contains(body, in.Join) || strings.Contains(body, `"install"`) {
				t.Fatalf("GET shows the install: %s", body)
			}
			if !strings.Contains(body, `"connected":false`) {
				t.Fatalf("GET lacks connected: %s", body)
			}
		}
		mustError(t, mustDo(t, member, http.MethodPost, serverURL+"/join", ""), http.StatusForbidden, "Only owners and admins can install and upgrade agents.")

		var reissued serverBody
		resp = mustDo(t, admin, http.MethodPost, serverURL+"/join", "")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status=%d: %s", resp.StatusCode, mustBody(t, resp))
		}
		mustDecode(t, resp, &reissued)
		if reissued.ID != created.ID || reissued.Install == nil || reissued.Install.Join == "" || reissued.Install.Join == in.Join {
			t.Fatalf("reissued=%+v, want a new join for %v", reissued, created.ID)
		}

		mustError(t, mustDo(t, admin, http.MethodPost, serverURL+"/upgrade", ""), http.StatusConflict, "The server's agent isn't connected.")
		mustError(t, mustDo(t, member, http.MethodGet, serverURL+"/agent", ""), http.StatusConflict, "The server's agent isn't connected.")

		resp = mustDo(t, newClient(t), http.MethodGet, o.url+"/agent/v1/install.sh", "")
		if body := mustBody(t, resp); resp.StatusCode != http.StatusOK || !strings.HasPrefix(body, "#!/bin/sh") {
			t.Fatalf("install.sh: status=%d: %.40s", resp.StatusCode, body)
		}
	})

	t.Run("Ports", func(t *testing.T) {
		for _, tt := range []struct {
			body        string
			ipv6        string
			ssh, listen int
		}{
			{`{"name":"no-address"}`, "", 0, 0},
			{`{"name":"v6","address":"2001:db8::10"}`, "2001:db8::10", 22, 0},
			{`{"name":"no-ssh","address":"192.0.2.11","sshPort":0}`, "", 0, 0},
			{`{"name":"own-ssh","address":"192.0.2.12","sshPort":2222}`, "", 2222, 0},
		} {
			resp := mustDo(t, admin, http.MethodPost, base+"/servers", tt.body)
			if resp.StatusCode != http.StatusCreated {
				t.Fatalf("%s: status=%d: %s", tt.body, resp.StatusCode, mustBody(t, resp))
			}
			var s serverBody
			mustDecode(t, resp, &s)
			if s.SSHPort != tt.ssh || s.ListenPort != tt.listen || (tt.ipv6 != "" && s.IPv6 != netip.MustParseAddr(tt.ipv6)) {
				t.Fatalf("%s: SSHPort=%d ListenPort=%d IPv6=%v", tt.body, s.SSHPort, s.ListenPort, s.IPv6)
			}
		}
	})

	t.Run("ErrInvalid", func(t *testing.T) {
		e := mustError(t, mustDo(t, admin, http.MethodPost, base+"/servers", `{"name":"Web 1","address":"192.0.2.300","listenPort":70000}`), http.StatusBadRequest, "Check the fields below.")
		mustFieldErrors(t, e, map[string][]string{"address": {deploykit.FieldInvalid}, "name": {deploykit.FieldInvalid}, "listenPort": {deploykit.FieldInvalid}})
		e = mustError(t, mustDo(t, admin, http.MethodPost, base+"/servers", `{"name":"web-1","address":"fe80::1%en0"}`), http.StatusBadRequest, "Check the fields below.")
		mustFieldErrors(t, e, map[string][]string{"address": {deploykit.FieldInvalid}})
	})

	t.Run("ErrMember", func(t *testing.T) {
		mustError(t, mustDo(t, member, http.MethodPost, base+"/servers", `{"name":"web-9"}`), http.StatusForbidden, "Only owners and admins can make and delete servers.")
	})

	t.Run("Delete", func(t *testing.T) {
		var s serverBody
		mustDecode(t, mustDo(t, admin, http.MethodPost, base+"/servers", `{"name":"db-2"}`), &s)
		serverURL := base + "/servers/" + s.ID.String()
		if resp := mustDo(t, admin, http.MethodDelete, serverURL, ""); resp.StatusCode != http.StatusAccepted {
			t.Fatalf("status=%d: %s", resp.StatusCode, mustBody(t, resp))
		}
		mustEventually(t, "the server to be gone", func() bool {
			return mustDo(t, admin, http.MethodGet, serverURL, "").StatusCode == http.StatusNotFound
		})
	})
}

func TestServerSecurityUpdates(t *testing.T) {
	t.Parallel()

	o := startOrganizationWith(t, noEnv)
	admin := mustLogIn(t, o.url, "ana@example.com", password)
	servers := o.url + "/api/organizations/" + o.org.ID.String() + "/servers"
	type response struct {
		ID              deploykit.ServerID `json:"id"`
		SecurityUpdates bool               `json:"securityUpdates"`
		Baseline        []struct {
			Item    string `json:"item"`
			State   string `json:"state"`
			Output  string `json:"output"`
			Problem *struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"problem"`
		} `json:"baseline"`
	}
	must := func(method, url, body string, want bool) response {
		t.Helper()
		var got response
		mustDecode(t, mustDo(t, admin, method, url, body), &got)
		if got.ID.IsZero() || got.SecurityUpdates != want || got.Baseline == nil {
			t.Fatalf("%s %s: %+v, want security updates %v and a baseline that is a list", method, url, got, want)
		}
		return got
	}

	must(http.MethodPost, servers, `{"name":"web-1","securityUpdates":false}`, false)
	server := must(http.MethodPost, servers, `{"name":"web-2"}`, true)
	url := servers + "/" + server.ID.String()
	must(http.MethodPatch, url, `{}`, true)
	must(http.MethodPatch, url, `{"securityUpdates":false}`, false)
	must(http.MethodGet, url, "", false)

	if err := sqlite.NewServerAppService(o.db, nil).RecordBaseline(context.Background(), o.org.ID, server.ID, []*deploykit.BaselineReport{
		{Item: deploykit.BaselineDocker, Want: deploykit.BaselineOn, State: deploykit.BaselineFailed, Since: time.Now(), Problem: deploykit.BaselineNoSpace, Output: "df"},
		{Item: deploykit.BaselineTimeSync, Want: deploykit.BaselineOn, State: deploykit.BaselineOK, Since: time.Now()},
	}); err != nil {
		t.Fatal(err)
	}
	got := must(http.MethodGet, url, "", false).Baseline
	if len(got) != 2 || got[0].State != "failed" || got[0].Output != "df" || got[0].Problem == nil || got[0].Problem.Code != "no_space" || got[0].Problem.Message != "The server's disk is full." || got[1].Problem != nil {
		t.Errorf("baseline=%+v", got)
	}
}

func TestServerNetwork(t *testing.T) {
	t.Parallel()

	o := startOrganizationWith(t, noEnv)
	admin := mustLogIn(t, o.url, "ana@example.com", password)
	servers := o.url + "/api/organizations/" + o.org.ID.String() + "/servers"
	type response struct {
		ID             deploykit.ServerID `json:"id"`
		NetworkAddress string             `json:"networkAddress"`
		Network        *struct {
			Key     string `json:"key"`
			Problem struct {
				Code    string         `json:"code"`
				Message string         `json:"message"`
				Params  map[string]any `json:"params"`
			} `json:"problem"`
			Peers []struct {
				ServerID deploykit.ServerID `json:"serverId"`
				State    string             `json:"state"`
				Since    time.Time          `json:"since"`
				Endpoint string             `json:"endpoint"`
			} `json:"peers"`
		} `json:"network"`
	}
	must := func(method, url, body string) (got response) {
		t.Helper()
		mustDecode(t, mustDo(t, admin, method, url, body), &got)
		return got
	}
	web1, web2 := must(http.MethodPost, servers, `{"name":"web-1"}`), must(http.MethodPost, servers, `{"name":"web-2"}`)
	if web1.NetworkAddress != "10.93.0.1" || web2.NetworkAddress != "10.93.0.2" || web1.Network != nil {
		t.Fatalf("web-1=%+v web-2=%+v, want an address each and nothing reported", web1, web2)
	}

	since := time.Now().UTC().Truncate(time.Second)
	if _, err := sqlite.NewServerAppService(o.db, nil).RecordNetwork(context.Background(), o.org.ID, web1.ID, &deploykit.NetworkReport{
		Key: "k", Problem: deploykit.NetworkPortTaken,
		Peers: []deploykit.PeerReport{{ServerID: web2.ID, State: deploykit.PeerUnreachable, Since: since, Endpoint: netip.MustParseAddrPort("192.0.2.2:51830")}},
	}); err != nil {
		t.Fatal(err)
	}
	got := must(http.MethodGet, servers+"/"+web1.ID.String(), "").Network
	if got == nil || got.Problem.Code != "port_taken" || got.Problem.Message != "Another program on the server uses UDP port 51830, which the private network needs." || got.Problem.Params["port"] != 51830.0 {
		t.Fatalf("network=%+v", got)
	}
	if len(got.Peers) != 1 || got.Peers[0].ServerID != web2.ID || got.Peers[0].State != "unreachable" || !got.Peers[0].Since.Equal(since) {
		t.Errorf("peers=%+v", got.Peers)
	}
	if got.Key != "" || got.Peers[0].Endpoint != "" {
		t.Errorf("network=%+v, want neither its key nor addresses only servers need", got)
	}
}
