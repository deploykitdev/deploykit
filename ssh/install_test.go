package ssh

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/deploykitdev/deploykit"
)

func providerServer(t *testing.T, d *testDeploykit) *deploykit.Server {
	t.Helper()
	srv := &deploykit.Server{Name: "p", ConnectionID: deploykit.NewID[deploykit.Connection](&deploykit.IDGenerator{}, d.Now())}
	if err := d.CreateServer(context.Background(), org, srv); err != nil {
		t.Fatal(err)
	}
	return srv
}

func TestAgentService_Install(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	ctx := context.Background()

	t.Run("OK", func(t *testing.T) {
		srv, _ := d.newServer(t, &deploykit.Server{ListenPort: 8722})
		in, err := d.Install(srv, "")
		if err != nil {
			t.Fatal(err)
		}
		j, err := decodeJoin(in.Join)
		if err != nil || j.ServerID != srv.ID.String() || j.URL != d.url || j.Listen != ":8722" || !strings.HasPrefix(j.Token, tokenPrefix) {
			t.Fatalf("join: %+v, %v", j, err)
		}
		if !strings.Contains(in.OneLiner, d.url+installPath) || !strings.Contains(in.OfflineOneLiner, "base64 -d") {
			t.Errorf("one-liners: %q, %q", in.OneLiner, in.OfflineOneLiner)
		}
		if !strings.Contains(strings.Join(in.Args, " "), runtime.GOARCH+"="+sha256Hex([]byte("build "+runtime.GOARCH))) {
			t.Errorf("args %v carry no hash of the build", in.Args)
		}
	})
	t.Run("RetriedIsIdentical", func(t *testing.T) {
		srv, _ := d.newServer(t, nil)
		a, _ := d.Install(srv, "")
		b, _ := d.Install(d.st.server(srv.ID), "")
		if a.CloudInit != b.CloudInit || a.Join != b.Join {
			t.Fatal("two renders of one server's install differ")
		}
	})
	t.Run("CarriesNoPrivateKey", func(t *testing.T) {
		srv := providerServer(t, d)
		in, err := d.Install(srv, "")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(in.CloudInit, "ssh_keys") || strings.Contains(in.CloudInit, "PRIVATE KEY") {
			t.Errorf("a cloud-init any process on the server can read carries a private key:\n%s", in.CloudInit)
		}
		if want := authorizedKey(d.keys[0].root.PublicKey()); in.RootKey != want {
			t.Errorf("root key %q, want %q", in.RootKey, want)
		}
		if srv.SSHHostKey != "" {
			t.Errorf("deploykit trusts %q before the agent reported a host key", srv.SSHHostKey)
		}
	})
	t.Run("ErrJoinSpent", func(t *testing.T) {
		_, join := d.newServer(t, nil)
		j, _ := decodeJoin(join)
		a := newAgent(t, join, nil)
		if err := a.check(ctx, d.url); err != nil {
			t.Fatal(err)
		}
		id, _ := deploykit.ParseID[deploykit.Server](j.ServerID)
		if _, err := d.Install(d.st.server(id), ""); deploykit.ErrorCode(err) != deploykit.ECONFLICT {
			t.Fatalf("install after joining: %v, want ECONFLICT", err)
		}
	})
}

func TestAgentService_Install_CloudInitCarriesTheInstaller(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	srv, _ := d.newServer(t, nil)
	in, err := d.Install(srv, "")
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	d.Handler().ServeHTTP(w, httptest.NewRequest("GET", installPath, nil))
	if got := cloudInitFile(t, in.CloudInit, "/run/deploykit/install.sh"); got != w.Body.String() {
		t.Errorf("the cloud-init's installer is not the one deploykit serves:\n%s", got)
	}
	if !strings.Contains(in.CloudInit, `runcmd:
  - ["sh", "/run/deploykit/install.sh", "--join"`) {
		t.Errorf("the cloud-init doesn't run the installer it carries:\n%s", in.CloudInit)
	}
	if strings.Contains(in.CloudInit, installPath) || strings.Contains(in.CloudInit, "curl") {
		t.Errorf("the cloud-init fetches the installer from deploykit:\n%s", in.CloudInit)
	}
}

func cloudInitFile(t *testing.T, cloudInit, path string) string {
	t.Helper()
	_, file, ok := strings.Cut(cloudInit, "  - path: "+path+"\n")
	if !ok {
		t.Fatalf("no %s in the cloud-init:\n%s", path, cloudInit)
	}
	_, content, _ := strings.Cut(file, "    content: ")
	content, _, _ = strings.Cut(content, "\n")
	b, err := base64.StdEncoding.DecodeString(content)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return string(b)
}

func TestAgentService_ReissueJoin_ForgetsTheHostKey(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	ctx := context.Background()
	srv := providerServer(t, d)
	reported := authorizedKey(newKeyPair(deploykit.NewKey()).session.PublicKey())
	if _, err := d.st.UpdateServer(ctx, org, srv.ID, deploykit.ServerUpdate{SSHHostKey: &reported}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ReissueJoin(ctx, other, srv.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
		t.Errorf("reissue under another organization: %v", err)
	}
	if got := d.st.server(srv.ID).SSHHostKey; got != reported {
		t.Errorf("another organization's reissue left deploykit trusting %q", got)
	}
	got, err := d.ReissueJoin(ctx, org, srv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.SSHHostKey != "" {
		t.Errorf("after a reissue deploykit trusts %q, want none until the agent reports it", got.SSHHostKey)
	}
}

func TestAgentService_ReissueJoin_ReadyServerRunsAgain(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	ctx := context.Background()
	srv := providerServer(t, d)
	ready := deploykit.ServerReady
	if _, err := d.st.UpdateServer(ctx, org, srv.ID, deploykit.ServerUpdate{Status: &ready}); err != nil {
		t.Fatal(err)
	}
	got, err := d.ReissueJoin(ctx, org, srv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != deploykit.ServerRunning {
		t.Errorf("status = %s, want running", got.Status)
	}
}

func TestAgentService_ReissueJoin_EndsTheLiveSession(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		d := newDeploykitInMemory(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
		connected := func() (*deploykit.Server, *session) {
			srv, join := d.newServer(t, nil)
			a := newAgent(t, join, nil)
			a.HTTPClient = d.httpClient
			a.run(t)
			synctest.Wait()
			sess := d.current(srv.ID)
			if sess == nil {
				t.Fatal("no session")
			}
			return srv, sess
		}
		reissued, forgotten := connected()
		_, bystander := connected()
		if _, err := d.ReissueJoin(context.Background(), org, reissued.ID); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if forgotten.ctx.Err() == nil {
			t.Error("the forgotten agent keeps its session")
		}
		if bystander.ctx.Err() != nil {
			t.Error("another server's session ended too")
		}
	})
}

func TestAgentService_CreateServer_ErrNoBuilds(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	d.Builds = nil
	srv := &deploykit.Server{Name: "web-1", Status: deploykit.ServerRunning}
	if err := d.CreateServer(context.Background(), org, srv); !errors.Is(err, errNoBuilds) {
		t.Fatalf("create without builds: %v, want errNoBuilds", err)
	}
	if !srv.ID.IsZero() {
		t.Error("the server was recorded")
	}
}

func TestAgentService_Handler(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	h := d.Handler()
	for _, tc := range []struct {
		path string
		code int
		body string
	}{
		{installPath, http.StatusOK, "deploykit agent installer 1.0.0"},
		{distPath + "1.0.0/" + runtime.GOARCH, http.StatusOK, "build " + runtime.GOARCH},
		{distPath + "0.9.0/" + runtime.GOARCH, http.StatusNotFound, ""},
		{distPath + "1.0.0/mips", http.StatusNotFound, ""},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		b, _ := io.ReadAll(w.Body)
		if w.Code != tc.code || !strings.Contains(string(b), tc.body) {
			t.Errorf("GET %s: %d %q", tc.path, w.Code, b)
		}
	}
}
