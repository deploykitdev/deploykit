package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	nethttp "net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/http"
	"github.com/deploykitdev/deploykit/mock"
	"github.com/deploykitdev/deploykit/sqlite"
)

var joinExpires = time.Now().Add(time.Hour)

const (
	agentRelease = "0.5.0"
	oneLiner     = "curl -fsSL https://deploykit.example.com/agent/v1/install.sh | sudo sh -s -- --join 'dkj_1'"
)

func (d *fakeDeploykit) useServers(tb testing.TB, db *sqlite.DB) {
	tb.Helper()
	sealer, err := deploykit.NewSealer(deploykit.Keyring{Current: deploykit.NewKey()}, "connection")
	if err != nil {
		tb.Fatal(err)
	}
	d.organizations = sqlite.NewOrganizationService(db)
	d.connections = sqlite.NewConnectionService(db, sealer)
	d.servers = sqlite.NewServerService(db)
	d.baselines = sqlite.NewServerAppService(db, nil)
	d.cloud = &mock.ServerCloud{
		VerifyFn: func(context.Context) error { return nil },
		ServerOptionsFn: func(context.Context) (*deploykit.ServerOptions, error) {
			at := func(price string) []deploykit.SizeRegion {
				return []deploykit.SizeRegion{{Region: "fsn1", MonthlyPrice: price}, {Region: "hel1", MonthlyPrice: price}}
			}
			sizes := []deploykit.Size{
				{ID: "cx33", Arch: "amd64", CPUs: 4, MemoryMB: 8192, DiskGB: 80, Regions: at("6.49")},
				{ID: "cx23", Arch: "amd64", CPUs: 2, MemoryMB: 4096, DiskGB: 40, Regions: at("3.99")},
				{ID: "cax11", Arch: "arm64", CPUs: 2, MemoryMB: 4096, DiskGB: 40, Regions: at("4.29")[:1]},
			}
			sizes[0].Regions[1].SoldOut = true
			return &deploykit.ServerOptions{
				Currency: "EUR",
				Regions:  []deploykit.Region{{ID: "fsn1", Name: "Falkenstein", Country: "DE"}, {ID: "hel1", Name: "Helsinki", Country: "FI"}},
				Sizes:    sizes,
			}, nil
		},
		FindServerFn: func(context.Context, deploykit.ServerID) (*deploykit.CloudServer, error) {
			return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")
		},
		CreateServerFn: func(_ context.Context, req deploykit.ServerRequest) (*deploykit.CloudServer, error) {
			d.mustJoin(tb, req.ID, agentRelease)
			return &deploykit.CloudServer{CloudID: "1", Running: true, IPv4: netip.MustParseAddr("203.0.113.12")}, nil
		},
		DeleteServerFn: func(context.Context, deploykit.ServerID) error { return nil },
	}
	d.agents = &mock.AgentService{
		CreateServerFn: func(ctx context.Context, orgID deploykit.OrganizationID, s *deploykit.Server) error {
			s.JoinNonce, s.JoinExpiresAt = []byte("nonce"), joinExpires
			return d.servers.CreateServer(ctx, orgID, s)
		},
		InstallFn: func(*deploykit.Server, string) (*deploykit.AgentInstall, error) {
			return &deploykit.AgentInstall{Join: "dkj_1", OneLiner: oneLiner}, nil
		},
		ReissueJoinFn: func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.Server, error) {
			running := deploykit.ServerRunning
			return d.servers.UpdateServer(ctx, orgID, id, deploykit.ServerUpdate{Status: &running, ConnectedAt: &time.Time{}})
		},
		DisconnectFn: func(deploykit.OrganizationID, deploykit.ServerID) {},
	}
	provider := &mock.Provider{
		InfoFn: func() deploykit.ProviderInfo {
			return deploykit.ProviderInfo{Name: "hetzner", Title: "Hetzner", Capabilities: []deploykit.Capability{deploykit.CapabilityServers}}
		},
		ConnectFn: func(deploykit.Credentials) deploykit.Cloud { return d.cloud },
	}
	d.clouds = deploykit.NewClouds(deploykit.NewProviders(provider), d.connections, d.servers, d.agents, deploykit.NewServerSender(nil, nil))
	d.clouds.PollInterval = 10 * time.Millisecond
	if err := d.clouds.Open(); err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { d.clouds.Close() })
}

func (d *fakeDeploykit) mustOrganization(tb testing.TB, name string) *deploykit.Organization {
	tb.Helper()
	org := &deploykit.Organization{Name: name, Type: deploykit.OrganizationShared}
	if err := d.organizations.CreateOrganization(tb.Context(), org, d.user.ID); err != nil {
		tb.Fatal(err)
	}
	return org
}

func (d *fakeDeploykit) mustConnect(tb testing.TB, org *deploykit.Organization, name string) *deploykit.Connection {
	tb.Helper()
	conn := &deploykit.Connection{Provider: "hetzner", Name: name}
	if err := d.connections.CreateConnection(tb.Context(), org.ID, conn, deploykit.Credentials{}); err != nil {
		tb.Fatal(err)
	}
	return conn
}

func (d *fakeDeploykit) mustServer(tb testing.TB, org *deploykit.Organization, s *deploykit.Server) *deploykit.Server {
	tb.Helper()
	if err := d.servers.CreateServer(tb.Context(), org.ID, s); err != nil {
		tb.Fatal(err)
	}
	return s
}

func (d *fakeDeploykit) mustJoin(tb testing.TB, id deploykit.ServerID, version string) {
	orgs, _, err := d.organizations.FindOrganizations(context.Background(), d.user.ID, deploykit.OrganizationFilter{})
	if err != nil {
		tb.Error(err)
	}
	laterThanTheLast := time.Now().Add(time.Duration(d.joins.Add(1)) * time.Second)
	via := deploykit.CarrierDirect
	upd := deploykit.ServerUpdate{ConnectedAt: &laterThanTheLast, AgentVersion: &version, Via: &via}
	for _, org := range orgs {
		s, err := d.servers.UpdateServer(context.Background(), org.ID, id, upd)
		if err != nil {
			continue
		}
		if ready := deploykit.ServerReady; s.Status == deploykit.ServerRunning {
			if _, err := d.servers.UpdateServer(context.Background(), org.ID, id, deploykit.ServerUpdate{Status: &ready}); err != nil {
				tb.Error(err)
			}
		}
		return
	}
	tb.Errorf("no server %s", id)
}

func (c *computer) showServer(ctx context.Context, limitAnswer answerLimit, args ...string) (string, error) {
	var out bytes.Buffer
	ctx = http.WithClientTimeout(ctx, hung)
	err := runServerShow(ctx, limitAnswer, args, c.getenv, newTerminal(&out, c.getenv))
	return out.String(), err
}

func startWithServers(tb testing.TB) (*fakeDeploykit, *deploykit.Organization, *computer) {
	tb.Helper()
	d, c := startDeploykit(tb, "jo@example.com"), newComputer(tb)
	org := d.mustOrganization(tb, "Jo")
	c.mustLogInWithToken(tb, d.mustToken(tb), d.url)
	return d, org, c
}

func (c *computer) answer(tb testing.TB, answers string, args ...string) (stdout, stderr string, err error) {
	tb.Helper()
	var out, asked bytes.Buffer
	prompts := newTerminal(&asked, c.getenv)
	in := newInput(strings.NewReader(answers), prompts)
	in.interactive = true
	ctx := http.WithClientTimeout(tb.Context(), hung)
	err = dispatch(ctx, append([]string{"deployctl"}, args...), c.getenv, in, newTerminal(&out, c.getenv), prompts)
	return out.String(), asked.String(), err
}

func TestServerCreate(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		d, org, c := startWithServers(t)
		d.mustConnect(t, org, "Hetzner")
		c.mustRun(t, "✓ web-1 is ready at 203.0.113.12\n", "server", "create", "web-1", "--region", "fsn1", "--size", "cx23", "--yes")
		c.mustRun(t, "✓ web-1  Ready  203.0.113.12  fsn1  cx23\n", "server")
	})

	t.Run("AsksForWhatIsMissing", func(t *testing.T) {
		t.Parallel()
		d, org, c := startWithServers(t)
		d.mustConnect(t, org, "Main")
		d.mustConnect(t, org, "Client")
		out, asked, err := c.answer(t, "Client\nmars\nfsn1\n\nWEB\n\ny\n", "server", "create")
		if err != nil || out != "✓ fsn1-1 is ready at 203.0.113.12\n" {
			t.Fatalf("err=%v\n%s\n%s", err, out, asked)
		}
		for _, want := range []string{
			"1  Main    Hetzner\n",
			"1  fsn1  Falkenstein, DE  from €3.99 a month\n",
			"! Type a number from 1 to 2, or a name from the list",
			"1  cx23   x86  2 CPUs  4 GB  40 GB disk  €3.99 a month  recommended to start\n",
			"Size [cx23]:",
			"! Use lower-case letters",
			"Name [fsn1-1]:",
			"Hetzner will bill €3.99 a month before tax for fsn1-1, a cx23 in Falkenstein\n",
		} {
			if !strings.Contains(asked, want) {
				t.Errorf("%q wasn't asked:\n%s", want, asked)
			}
		}
	})

	t.Run("NothingIsMadeWithoutAYes", func(t *testing.T) {
		t.Parallel()
		d, org, c := startWithServers(t)
		d.mustConnect(t, org, "Hetzner")
		all := []string{"server", "create", "web-1", "--region", "fsn1", "--size", "cx23"}
		c.mustFail(t, "Creating web-1 costs money\n  Hetzner will bill €3.99 a month before tax for web-1, a cx23 in Falkenstein. Add --yes to go ahead.", all...)
		for _, answers := range []string{"\n", "n\n", ""} {
			if _, _, err := c.answer(t, answers, all...); err == nil {
				t.Errorf("%q made a server", answers)
			}
		}
		if _, n, err := d.servers.FindServers(t.Context(), org.ID, deploykit.ServerFilter{}); err != nil || n != 0 {
			t.Fatalf("%d servers, err=%v", n, err)
		}
	})

	t.Run("AFreeServerNeedsNoYes", func(t *testing.T) {
		t.Parallel()
		d, org, c := startWithServers(t)
		d.mustConnect(t, org, "Hetzner")
		d.cloud.ServerOptionsFn = func(context.Context) (*deploykit.ServerOptions, error) {
			return &deploykit.ServerOptions{
				Regions: []deploykit.Region{{ID: "local", Name: "This computer"}},
				Sizes:   []deploykit.Size{{ID: "small", Regions: []deploykit.SizeRegion{{Region: "local"}}}},
			}, nil
		}
		c.mustRun(t, "✓ web-1 is ready at 203.0.113.12\n", "server", "create", "web-1", "--size", "small")
	})

	t.Run("JSON", func(t *testing.T) {
		t.Parallel()
		d, org, c := startWithServers(t)
		d.mustConnect(t, org, "Hetzner")
		out, err := c.run(t, "server", "create", "web-1", "--region", "fsn1", "--size", "cx23", "--yes", "--json")
		if err != nil {
			t.Fatal(err)
		}
		var s http.ServerResponse
		if err := json.Unmarshal([]byte(out), &s); err != nil || s.Status != deploykit.ServerReady || s.IPv4.String() != "203.0.113.12" {
			t.Fatalf("err=%v\n%s", err, out)
		}
	})

	t.Run("ErrProviderRefuses", func(t *testing.T) {
		t.Parallel()
		d, org, c := startWithServers(t)
		d.mustConnect(t, org, "Hetzner")
		d.cloud.CreateServerFn = func(context.Context, deploykit.ServerRequest) (*deploykit.CloudServer, error) {
			return nil, deploykit.Errorf(deploykit.EFORBIDDEN, "The account has reached its server limit.")
		}
		c.mustFail(t, "✗ Couldn't create web-1\n  The account has reached its server limit.\n  Delete web-1 before you try again\n  Run  deployctl server delete web-1 --org Jo\n",
			"server", "create", "web-1", "--region", "fsn1", "--size", "cx23", "--yes", "--org", "Jo")
	})

	t.Run("StoppedWaiting", func(t *testing.T) {
		t.Parallel()
		d, org, c := startWithServers(t)
		d.mustConnect(t, org, "Hetzner")
		ctx, cancel := context.WithCancel(t.Context())
		d.cloud.CreateServerFn = func(ctx context.Context, _ deploykit.ServerRequest) (*deploykit.CloudServer, error) {
			cancel()
			<-ctx.Done()
			return nil, ctx.Err()
		}
		err := c.runWith(ctx, "", io.Discard, "server", "create", "web-1", "--region", "fsn1", "--size", "cx23", "--yes")
		if got := shown(err); got != "Stopped waiting. Deploykit is still setting up web-1\n" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("ErrWrongValues", func(t *testing.T) {
		t.Parallel()
		d, org, c := startWithServers(t)
		c.mustFail(t, "Connect one at "+d.url+"/"+org.ID.String()+"/settings/connections", "server", "create", "web-1")
		d.mustConnect(t, org, "Hetzner")
		d.mustServer(t, org, &deploykit.Server{Name: "web-1", Status: deploykit.ServerRunning})
		c.mustFail(t, "Name the server", "server", "create")
		c.mustFail(t, "Another server in this organization has this name", "server", "create", "web-1")
		c.mustFail(t, `"Web" can't be the server's name`, "server", "create", "Web")
		c.mustFail(t, "Choose one with --region, from fsn1, hel1", "server", "create", "web-2")
		c.mustFail(t, "Run  deployctl server options fsn1\n", "server", "create", "web-2", "--region", "fsn1")
		c.mustFail(t, `Hetzner has no region "mars"`, "server", "create", "web-2", "--region", "mars")
		c.mustFail(t, `Hetzner has no size "xxl"`, "server", "create", "web-2", "--size", "xxl")
		c.mustFail(t, "Hetzner has no cx33 left in hel1 right now", "server", "create", "web-2", "--region", "hel1", "--size", "cx33")
		c.mustFail(t, "Hetzner doesn't offer cax11 in hel1", "server", "create", "web-2", "--region", "hel1", "--size", "cax11")
		c.mustFail(t, `There is no connection "x"`, "server", "create", "web-2", "--connection", "x")
		client := d.mustConnect(t, org, "Client")
		c.mustFail(t, "\n  Client   "+client.ID.String()+"  Hetzner\n", "server", "create", "web-2", "--connection", "x")
		d.mustConnect(t, org, "Hetzner")
		c.mustFail(t, "Which connection?", "server", "create", "web-2")
		if _, asked, err := c.answer(t, "Hetzner\n", "server", "create", "web-2"); err == nil || strings.Count(asked, "Connection:") != 2 {
			t.Errorf("a name two connections share wasn't asked again: err=%v\n%s", err, asked)
		}
		c.mustFail(t, `There are 2 connections named "Hetzner"`, "server", "create", "web-2", "--connection", "Hetzner")
	})
}

func TestServerOptions(t *testing.T) {
	t.Parallel()
	d, org, c := startWithServers(t)
	d.mustConnect(t, org, "Hetzner")
	c.mustRun(t, "fsn1  Falkenstein, DE  from €3.99 a month\nhel1  Helsinki, FI     from €3.99 a month\n\nFor the sizes in one\nRun  deployctl server options <region>\n", "server", "options")
	c.mustRun(t, "cx23  x86  2 CPUs  4 GB  40 GB disk  €3.99 a month  recommended to start\n", "server", "options", "hel1")
	c.mustFail(t, "--json lists every region\n  Leave out hel1\n", "server", "options", "hel1", "--json")

	client := d.mustConnect(t, org, "Client")
	if out, err := c.run(t, "server", "options", "--connection", "Client"); err != nil || !strings.HasSuffix(out, "\nRun  deployctl server options <region> --connection "+client.ID.String()+"\n") {
		t.Fatalf("err=%v\n%s", err, out)
	}
	c.mustFail(t, "Run  deployctl server options fsn1 --connection "+client.ID.String()+"\n", "server", "create", "web-1", "--region", "fsn1", "--connection", "Client")
}

func TestServerAdd(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		d, org, c := startWithServers(t)
		var once sync.Once
		out := &lockedBuffer{on: func(written string) {
			if strings.Contains(written, oneLiner+"\n") {
				once.Do(func() {
					servers, _, err := d.servers.FindServers(context.Background(), org.ID, deploykit.ServerFilter{})
					if err != nil || len(servers) != 1 {
						t.Errorf("servers=%v err=%v", servers, err)
						return
					}
					d.mustJoin(t, servers[0].ID, agentRelease)
				})
			}
		}}
		if err := c.runWith(t.Context(), "", out, "server", "add", "nas", "--address", "192.168.1.20", "--ssh-port", "2222"); err != nil {
			t.Fatal(err)
		}
		if got := out.buf.String(); !strings.HasSuffix(got, "\n✓ nas is ready\n") {
			t.Fatalf("got\n%s", got)
		}
		servers, _, err := d.servers.FindServers(t.Context(), org.ID, deploykit.ServerFilter{})
		if err != nil || servers[0].IPv4.String() != "192.168.1.20" || servers[0].SSHPort != 2222 {
			t.Fatalf("server=%+v err=%v", servers[0], err)
		}
	})

	t.Run("AsksForNameAndAddress", func(t *testing.T) {
		t.Parallel()
		_, _, c := startWithServers(t)
		out, asked, err := c.answer(t, "nas\nhome\n\n", "server", "add", "--no-wait")
		if err != nil || !strings.HasPrefix(out, "Run this on nas to install its agent. It works once, until "+joinExpires.Local().Format("15:04")+"\n\n"+oneLiner) || !strings.Contains(asked, "! Enter an IPv4 or IPv6 address, or nothing") {
			t.Fatalf("err=%v\n%s\n%s", err, out, asked)
		}
	})

	t.Run("JSONDoesNotWait", func(t *testing.T) {
		t.Parallel()
		_, _, c := startWithServers(t)
		out, err := c.run(t, "server", "add", "nas", "--json")
		if err != nil {
			t.Fatal(err)
		}
		var s http.ServerResponse
		if err := json.Unmarshal([]byte(out), &s); err != nil || s.Install == nil || s.Install.OneLiner != oneLiner {
			t.Fatalf("err=%v\n%s", err, out)
		}
	})

	t.Run("SkipSecurityUpdates", func(t *testing.T) {
		t.Parallel()
		d, org, c := startWithServers(t)
		for _, args := range [][]string{{"with"}, {"without", "--skip-security-updates"}} {
			if _, err := c.run(t, append([]string{"server", "add", "--no-wait"}, args...)...); err != nil {
				t.Fatal(err)
			}
		}
		servers, _, err := d.servers.FindServers(t.Context(), org.ID, deploykit.ServerFilter{})
		if err != nil || len(servers) != 2 || !servers[0].SecurityUpdates || servers[1].SecurityUpdates {
			t.Fatalf("servers=%+v err=%v", servers, err)
		}
	})

	t.Run("ErrWrongValues", func(t *testing.T) {
		t.Parallel()
		_, _, c := startWithServers(t)
		c.mustFail(t, "Deploykit refused these values\n\n  --address  Enter an IPv4 or IPv6 address.\n", "server", "add", "nas", "--address", "home")
		c.mustFail(t, "--listen-port  Use a port from 1 to 65535.", "server", "add", "nas", "--address", "192.168.1.20", "--listen-port", "99999")
		c.mustFail(t, `Invalid value "ssh" for --ssh-port: use a number`, "server", "add", "nas", "--ssh-port", "ssh")
		c.mustFail(t, "Give the server's too, with --address", "server", "add", "nas", "--ssh-port", "2222")
	})
}

func TestServerShow_Baseline(t *testing.T) {
	t.Parallel()
	const on, off = deploykit.BaselineOn, deploykit.BaselineOff
	d, org, c := startWithServers(t)
	s := d.mustServer(t, org, &deploykit.Server{Name: "nas", Status: deploykit.ServerRunning})
	d.mustJoin(t, s.ID, "0.5.0")
	d.agents.InfoFn = func(context.Context, deploykit.OrganizationID, deploykit.ServerID) (*deploykit.AgentInfo, error) {
		return &deploykit.AgentInfo{OS: "Debian 13", Arch: "amd64"}, nil
	}
	dockerFailed := &deploykit.BaselineReport{Item: deploykit.BaselineDocker, Want: on, State: deploykit.BaselineFailed, Problem: deploykit.BaselineNoSpace, Output: "E: full\x1b[31m"}
	updates := func(want deploykit.BaselineWant, state deploykit.BaselineState) *deploykit.BaselineReport {
		return &deploykit.BaselineReport{Item: deploykit.BaselineSecurityUpdates, Want: want, State: state, Problem: map[bool]deploykit.BaselineProblem{true: deploykit.BaselineConfigFailed}[state == deploykit.BaselineFailed]}
	}
	for _, tt := range []struct {
		name    string
		setting deploykit.BaselineWant
		reports []*deploykit.BaselineReport
		status  string
		want    string
		not     string
	}{
		{"AllRight", on, []*deploykit.BaselineReport{updates(on, deploykit.BaselineOK)}, "✓ nas  Ready", "Updates  security updates install by themselves\n", "couldn't"},
		{"Off", off, []*deploykit.BaselineReport{updates(off, deploykit.BaselineOK)}, "✓ nas  Ready", "Updates  security updates are up to you\n", "couldn't"},
		{"DockerFailed", on, []*deploykit.BaselineReport{dockerFailed}, "! nas  Needs attention", "! Deploykit couldn't keep Docker running. The server's disk is full, and it keeps trying\nE: full\n", "Updates"},
		{"DockerFixing", on, []*deploykit.BaselineReport{{Item: deploykit.BaselineDocker, Want: on, State: deploykit.BaselineFixing}}, "✓ nas  Ready", "Docker  being set up\n", "couldn't"},
		{"NotTurnedOffYet", off, []*deploykit.BaselineReport{updates(on, deploykit.BaselineOK)}, "✓ nas  Ready", "Updates  automatic security updates aren't off yet\n", "couldn't"},
		{"NotTurnedOnYet", on, []*deploykit.BaselineReport{updates(off, deploykit.BaselineOK)}, "✓ nas  Ready", "Updates  security updates aren't automatic yet\n", "couldn't"},
		{"FailureFromBeforeTheChange", off, []*deploykit.BaselineReport{updates(on, deploykit.BaselineFailed)}, "✓ nas  Ready", "Updates  automatic security updates aren't off yet\n", "couldn't"},
		{"NotTurnedOff", off, []*deploykit.BaselineReport{updates(off, deploykit.BaselineFailed)}, "! nas  Needs attention", "! Deploykit couldn't turn automatic security updates off.", "up to you"},
		{"Unsupported", on, []*deploykit.BaselineReport{updates(on, deploykit.BaselineUnsupported)}, "✓ nas  Ready", "Updates  security updates can't be automatic on this system\n", "couldn't"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := d.servers.UpdateServer(t.Context(), org.ID, s.ID, deploykit.ServerUpdate{SecurityUpdates: new(tt.setting == on)}); err != nil {
				t.Fatal(err)
			}
			if err := d.baselines.RecordBaseline(t.Context(), org.ID, s.ID, tt.reports); err != nil {
				t.Fatal(err)
			}
			out, err := c.showServer(t.Context(), context.WithCancel, "nas")
			if err != nil || !strings.HasPrefix(out, tt.status+"\n") || !strings.Contains(out, tt.want) || strings.Contains(out, tt.not) {
				t.Errorf("err=%v\n%s", err, out)
			}
		})
	}
}

func TestServerShow_Network(t *testing.T) {
	t.Parallel()
	d, org, c := startWithServers(t)
	s := d.mustServer(t, org, &deploykit.Server{Name: "nas", Status: deploykit.ServerRunning})
	d.mustJoin(t, s.ID, "0.5.0")
	d.agents.InfoFn = func(context.Context, deploykit.OrganizationID, deploykit.ServerID) (*deploykit.AgentInfo, error) {
		return &deploykit.AgentInfo{OS: "Debian 13", Arch: "amd64"}, nil
	}
	peer := func(n byte, state deploykit.PeerState) deploykit.PeerReport {
		return deploykit.PeerReport{ServerID: deploykit.ServerID{n}, State: state}
	}
	for _, tt := range []struct {
		name   string
		report *deploykit.NetworkReport
		want   string
		not    string
	}{
		{"Alone", &deploykit.NetworkReport{}, "✓ nas  Ready\n", "Network"},
		{"One", &deploykit.NetworkReport{Peers: []deploykit.PeerReport{peer(1, deploykit.PeerConnected)}}, "Network  10.93.0.1, connected to 1 of 1 other server\n", "couldn't"},
		{"NotAll", &deploykit.NetworkReport{Peers: []deploykit.PeerReport{peer(1, deploykit.PeerConnected), peer(2, deploykit.PeerUnreachable), peer(3, deploykit.PeerConnecting)}}, "Network  10.93.0.1, connected to 1 of 3 other servers\n", "couldn't"},
		{"Problem", &deploykit.NetworkReport{Problem: deploykit.NetworkPortTaken, Output: "in use\x1b[31m", Peers: []deploykit.PeerReport{peer(1, deploykit.PeerUnreachable)}}, "! Deploykit couldn't connect it to your other servers. Another program on the server uses UDP port 51830, which the private network needs, and it keeps trying\nin use\n", "\x1b"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := d.baselines.RecordNetwork(t.Context(), org.ID, s.ID, tt.report); err != nil {
				t.Fatal(err)
			}
			out, err := c.showServer(t.Context(), context.WithCancel, "nas")
			if err != nil || !strings.HasPrefix(out, "✓ nas  Ready\n") || !strings.Contains(out, tt.want) || strings.Contains(out, tt.not) {
				t.Errorf("err=%v\n%s", err, out)
			}
		})
	}
}

func TestServerShow(t *testing.T) {
	t.Parallel()
	d, org, c := startWithServers(t)
	s := d.mustServer(t, org, &deploykit.Server{Name: "nas", Status: deploykit.ServerRunning, IPv4: netip.MustParseAddr("192.168.1.20")})
	if out, err := c.run(t, "server", "show", "nas"); err != nil || !strings.HasSuffix(out, "! Its agent hasn't connected. For a new command to install it\n  Run  deployctl server agent install nas\n") {
		t.Fatalf("err=%v\n%s", err, out)
	}

	d.mustJoin(t, s.ID, "0.4.0")
	d.agents.InfoFn = func(context.Context, deploykit.OrganizationID, deploykit.ServerID) (*deploykit.AgentInfo, error) {
		return &deploykit.AgentInfo{OS: "Debian 13\x1b[31m", Arch: "amd64", Docker: "29.1.3"}, nil
	}
	d.agents.LiveMetricsFn = func(context.Context, deploykit.OrganizationID, deploykit.ServerID, time.Time) (*deploykit.LiveMetrics, error) {
		return &deploykit.LiveMetrics{Samples: []*deploykit.ServerMetrics{{Cores: 4, CPU: 0.123, MemoryUsed: 2 << 30, MemoryTotal: 8 << 30, DiskUsed: 10 << 30, DiskTotal: 100 << 30}}}, nil
	}
	want := "\nAgent   0.4.0 (0.5.0 available), connected directly\nSystem  Debian 13, amd64\nDocker  29.1.3\nCPU     12% of 4 cores\nMemory  2.0 of 8.0 GB, 25%\nDisk    10.0 of 100.0 GB, 10%\n"
	for _, name := range []string{"nas", s.ID.String()} {
		if out, err := c.showServer(t.Context(), context.WithCancel, name); err != nil || !strings.HasPrefix(out, "✓ nas  Ready\n") || !strings.HasSuffix(out, want) {
			t.Fatalf("%s: err=%v\n%s", name, err, out)
		}
	}
	out, err := c.showServer(t.Context(), context.WithCancel, "nas", "--json")
	var got serverDetails
	if err != nil || json.Unmarshal([]byte(out), &got) != nil || got.Name != "nas" || got.Usage == nil || got.Agent == nil {
		t.Fatalf("err=%v\n%s", err, out)
	}
	c.mustFail(t, "There is no server \"web\"\n  Run  deployctl server\n", "server", "show", "web")
	c.mustFail(t, "Flags go after the command\n  Put them at the end\n", "server", "--org", "Jo", "show", "nas")
	c.mustFail(t, "Flags go after the command", "server", "--org", "Jo", "agent", "install", "nas")
	c.mustFail(t, "Flags go after the command", "server", "agent", "--org", "Jo", "install", "nas")
	c.mustRun(t, "✓ nas  Ready  192.168.1.20  your own server\n", "server", "list")
	c.mustRun(t, "✓ nas  Ready  192.168.1.20  your own server\n", "server", "--org", "Jo", "list")
	c.mustFail(t, "There is no flag -y\n", "server", "delete", "nas", "-y")
	c.mustFail(t, "There is no flag --y\n", "server", "delete", "nas", "--y=1")
	c.mustFail(t, `There is no command "server shw"`, "server", "--org", "Jo", "shw")

	var timeIsUp context.CancelFunc
	limitedByHand := func(ctx context.Context) (context.Context, context.CancelFunc) {
		ctx, timeIsUp = context.WithCancel(ctx)
		return ctx, timeIsUp
	}
	d.agents.LiveMetricsFn = func(ctx context.Context, _ deploykit.OrganizationID, _ deploykit.ServerID, _ time.Time) (*deploykit.LiveMetrics, error) {
		timeIsUp()
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if out, err := c.showServer(t.Context(), limitedByHand, "nas"); err != nil || !strings.Contains(out, "System  Debian 13, amd64\n") || !strings.HasSuffix(out, "\n! Its agent didn't answer, so its usage is missing\n") {
		t.Fatalf("err=%v\n%s", err, out)
	}
	ctx, stop := context.WithCancel(t.Context())
	d.agents.LiveMetricsFn = func(ctx context.Context, _ deploykit.OrganizationID, _ deploykit.ServerID, _ time.Time) (*deploykit.LiveMetrics, error) {
		stop()
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if half, err := c.showServer(ctx, context.WithCancel, "nas", "--json"); shown(err) != "Stopped\n" || half != "" {
		t.Fatalf("err=%v\n%s", err, half)
	}
}

func TestServerShow_DisconnectedShowsItsNetworkFromBefore(t *testing.T) {
	t.Parallel()
	d, org, c := startWithServers(t)
	s := d.mustServer(t, org, &deploykit.Server{Name: "nas", Status: deploykit.ServerReady})
	if _, err := d.baselines.RecordNetwork(t.Context(), org.ID, s.ID, &deploykit.NetworkReport{Peers: []deploykit.PeerReport{{ServerID: deploykit.ServerID{1}, State: deploykit.PeerConnected}}}); err != nil {
		t.Fatal(err)
	}
	out, err := c.run(t, "server", "show", "nas")
	if err != nil || !strings.HasSuffix(out, "\n  Run  deployctl server agent install nas\n") {
		t.Errorf("err=%v\n%s", err, out)
	}
	for _, want := range []string{
		"Network  10.93.0.1, last connected to 1 of 1 other server\n",
		"\n! Its agent isn't connected, and deploykit keeps trying to reach it.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestServerDelete_NamesTheDeploykitWithSeveralLogins(t *testing.T) {
	t.Parallel()
	d, org, c := startWithServers(t)
	d.mustServer(t, org, &deploykit.Server{Name: "nas", Status: deploykit.ServerRunning})
	c.mustFail(t, "This removes nas from deploykit", "server", "delete", "nas")

	other := startDeploykit(t, "jo@example.com")
	c.mustLogInWithToken(t, other.mustToken(t), other.url, "--context", "other")
	want := "This removes nas on " + strings.TrimPrefix(d.url, "http://") + " from deploykit"
	c.mustFail(t, want, "server", "delete", "nas", "--context", "default")
	if _, asked, _ := c.answer(t, "\n", "server", "delete", "nas", "--context", "default"); !strings.Contains(strings.Join(strings.Fields(asked), " "), want) {
		t.Fatal(asked)
	}
	d.mustOrganization(t, "Acme")
	c.mustFail(t, "This removes nas in Jo on ", "server", "delete", "nas", "--context", "default", "--org", "Jo")
}

func TestServerDelete(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		d, org, c := startWithServers(t)
		conn := d.mustConnect(t, org, "Hetzner")
		d.mustServer(t, org, &deploykit.Server{Name: "web-1", ConnectionID: conn.ID, Region: "fsn1", Size: "cx23", Status: deploykit.ServerReady})

		c.mustFail(t, "Deleting web-1 needs your confirmation\n  This deletes web-1 and its disks at Hetzner. Nothing on them can be recovered. Add --yes to go ahead.", "server", "delete", "web-1")
		if _, _, err := c.answer(t, "y\n", "server", "delete", "web-1"); err == nil {
			t.Fatal("deleted without its name")
		}
		if _, err := c.run(t, "server", "delete", "web-1", "--forget", "--yes"); shown(err) != "✗ Only a failed server can be forgotten, and web-1 hasn't failed\n" {
			t.Fatal(shown(err))
		}
		c.mustRun(t, "! web-1  Disconnected  no address  fsn1  cx23\n", "server")

		out, asked, err := c.answer(t, "web-1\n", "server", "delete", "web-1")
		if err != nil || out != "✓ Deleted web-1\n" || !strings.Contains(asked, "! This deletes web-1 and its disks at Hetzner") {
			t.Fatalf("err=%v\n%s\n%s", err, out, asked)
		}
		c.mustRun(t, "There are no servers yet\nRun  deployctl server create\n", "server")
	})

	t.Run("OwnServer", func(t *testing.T) {
		t.Parallel()
		d, org, c := startWithServers(t)
		s := d.mustServer(t, org, &deploykit.Server{Name: "nas", Status: deploykit.ServerRunning})
		d.mustJoin(t, s.ID, agentRelease)
		c.mustRun(t, "✓ Removed nas from deploykit\n\nTo remove its agent too, run this on nas\ncurl -fsSL "+d.url+"/agent/v1/install.sh | sudo sh -s -- --uninstall\n", "server", "delete", "nas", "--yes")
	})

	t.Run("Forget", func(t *testing.T) {
		t.Parallel()
		d, org, c := startWithServers(t)
		conn := d.mustConnect(t, org, "Hetzner")
		d.mustServer(t, org, &deploykit.Server{Name: "web-1", ConnectionID: conn.ID, Region: "fsn1", Size: "cx23", Status: deploykit.ServerReady})
		d.cloud.DeleteServerFn = func(context.Context, deploykit.ServerID) error {
			return deploykit.Errorf(deploykit.EFORBIDDEN, "Hetzner refused this token.")
		}
		c.mustFail(t, "Couldn't delete web-1\n  Hetzner refused this token.\n  Try again, or if it is already gone at Hetzner, only forget it\n  Run  deployctl server delete web-1 --forget\n", "server", "delete", "web-1", "--yes")
		c.mustFail(t, "it is still billed", "server", "delete", "web-1", "--forget")
		c.mustRun(t, "✓ Removed web-1 from deploykit\n", "server", "delete", "web-1", "--forget", "--yes")
	})
}

func TestServerAgentInstall(t *testing.T) {
	t.Parallel()
	d, org, c := startWithServers(t)
	s := d.mustServer(t, org, &deploykit.Server{Name: "nas", Status: deploykit.ServerRunning})
	if out, err := c.run(t, "server", "agent", "install", "nas", "--no-wait"); err != nil || !strings.HasSuffix(out, "\n"+oneLiner+"\n") {
		t.Fatalf("err=%v\n%s", err, out)
	}
	d.mustJoin(t, s.ID, agentRelease)
	c.mustFail(t, "This cuts off the agent nas has now", "server", "agent", "install", "nas")
	if _, _, err := c.answer(t, "\n", "server", "agent", "install", "nas"); err == nil {
		t.Fatal("cut off without a yes")
	}
	c.mustRun(t, "✓ nas  Ready  no address  your own server\n", "server")
	if _, _, err := c.answer(t, "y\n", "server", "agent", "install", "nas", "--no-wait"); err != nil {
		t.Fatal(err)
	}
	c.mustRun(t, "  nas  Waiting for the agent  no address  your own server\n", "server")
}

func TestServerAgentInstall_ErrNotWaitingForAnAgent(t *testing.T) {
	t.Parallel()
	d, org, c := startWithServers(t)
	d.agents.ReissueJoinFn = nil
	d.clouds.Close()
	conn := d.mustConnect(t, org, "Hetzner")
	d.mustServer(t, org, &deploykit.Server{Name: "web-1", ConnectionID: conn.ID, Region: "fsn1", Size: "cx23", Status: deploykit.ServerFailed, Problem: deploykit.Errorf(deploykit.EFORBIDDEN, "Hetzner refused this token.")})
	d.mustServer(t, org, &deploykit.Server{Name: "web-2", ConnectionID: conn.ID, Region: "fsn1", Size: "cx23", Status: deploykit.ServerDeleting})
	c.mustFail(t, "A failed server can't get an agent\n  Run  deployctl server show web-1\n", "server", "agent", "install", "web-1", "--yes")
	c.mustFail(t, "Someone is deleting web-2", "server", "agent", "install", "web-2", "--yes")
}

func TestInstallCommand_BehindAProxyThatHidesTheAddress(t *testing.T) {
	t.Parallel()
	d, _, _ := startWithServers(t)
	proxyURL := d.mustProxy(t, func(*nethttp.Request) {})
	d.agents.InstallFn = func(_ *deploykit.Server, fallbackURL string) (*deploykit.AgentInstall, error) {
		return &deploykit.AgentInstall{Join: "dkj_1", OneLiner: "from " + fallbackURL}, nil
	}
	ci := (&computer{}).with("DEPLOYCTL_URL", proxyURL).with("DEPLOYCTL_TOKEN", d.mustToken(t))
	for _, args := range [][]string{{"server", "add", "nas"}, {"server", "agent", "install", "nas"}} {
		if out, err := ci.run(t, append(args, "--no-wait")...); err != nil || !strings.HasSuffix(out, "\nfrom "+proxyURL+"\n") {
			t.Errorf("deployctl %s: err=%v\n%s", strings.Join(args, " "), err, out)
		}
	}
}

func TestCtrlC_LeavesAChangeItsAnswer(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		command string
		out     string
		stillOn string
	}{
		{"server create web-2 --region fsn1 --size cx23 --yes", "", "Deploykit is still setting up web-2"},
		{"server add pi", oneLiner, "The command above still works"},
		{"server agent install nas", oneLiner, "The command above still works"},
		{"server delete nas --yes", "", "Deploykit is still deleting nas"},
		{"server delete web-1 --forget --yes", "✓ Removed web-1 from deploykit\n", ""},
		{"logout", "✓ Logged out of ", ""},
	} {
		t.Run(tt.command, func(t *testing.T) {
			t.Parallel()
			d, c := startDeploykit(t, "jo@example.com"), newComputer(t)
			org := d.mustOrganization(t, "Jo")
			conn := d.mustConnect(t, org, "Hetzner")
			d.mustServer(t, org, &deploykit.Server{Name: "nas", Status: deploykit.ServerRunning})
			d.mustServer(t, org, &deploykit.Server{Name: "web-1", ConnectionID: conn.ID, Region: "fsn1", Size: "cx23", Status: deploykit.ServerFailed, Problem: deploykit.Errorf(deploykit.EFORBIDDEN, "Hetzner refused this token.")})
			ctx, ctrlC := context.WithCancel(t.Context())
			defer ctrlC()
			proxyURL := d.mustProxy(t, func(r *nethttp.Request) {
				if r.Method != nethttp.MethodGet {
					ctrlC()
				}
			})
			if err := saveLogin(c.getenv, defaultContext, login{URL: proxyURL, Token: d.mustToken(t), OwnsToken: true}); err != nil {
				t.Fatal(err)
			}

			var out bytes.Buffer
			err := c.runWith(ctx, "", &out, strings.Fields(tt.command)...)
			if ctx.Err() == nil {
				t.Fatalf("it changed nothing: err=%v", err)
			}
			if !strings.Contains(out.String(), tt.out) {
				t.Errorf("output lacks %q:\n%s", tt.out, out.String())
			}
			if tt.stillOn == "" && err != nil || tt.stillOn != "" && (err == nil || shown(err) != "Stopped waiting. "+tt.stillOn+"\n") {
				t.Errorf("err=%v, want %q", err, tt.stillOn)
			}
		})
	}
}

func TestWatchServer_AMinuteWithoutAnAnswer(t *testing.T) {
	t.Parallel()
	watch := func(t *testing.T, find func(look int64) *deploykit.Server) (took time.Duration, err error) {
		t.Helper()
		var looks atomic.Int64
		srv := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, _ *nethttp.Request) {
			// testing/synctest: a goroutine reading an idle connection isn't durably blocked, so time would stop.
			w.Header().Set("Connection", "close")
			s := find(looks.Add(1))
			if s == nil {
				w.WriteHeader(nethttp.StatusBadGateway)
				return
			}
			json.NewEncoder(w).Encode(http.ServerResponse{Server: s})
		}))
		t.Cleanup(srv.Close)
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(http.WithClientTimeout(t.Context(), hung), time.Hour)
			defer cancel()
			o := &organization{Organization: &deploykit.Organization{ID: deploykit.OrganizationID{1}}, client: http.NewClient(srv.URL, "dkp_1")}
			started := time.Now()
			_, err = o.watchServer(ctx, newTerminal(io.Discard, func(string) string { return "" }), &http.ServerResponse{Server: &deploykit.Server{ID: deploykit.ServerID{1}}}, "", func(s *http.ServerResponse) (string, bool, error) {
				return "", s.Status == deploykit.ServerReady, nil
			})
			took = time.Since(started)
		})
		return took, err
	}

	t.Run("RiddenOutEachTime", func(t *testing.T) {
		t.Parallel()
		const silence = 30
		took, err := watch(t, func(look int64) *deploykit.Server {
			switch look {
			case silence:
				return &deploykit.Server{Status: deploykit.ServerRunning}
			case 2 * silence:
				return &deploykit.Server{Status: deploykit.ServerReady}
			}
			return nil
		})
		if err != nil || took <= longestSilence {
			t.Errorf("err=%v after %s", err, took)
		}
	})

	t.Run("ErrLonger", func(t *testing.T) {
		t.Parallel()
		took, err := watch(t, func(int64) *deploykit.Server { return nil })
		if err == nil || !strings.HasSuffix(err.Error(), "answered 502 Bad Gateway") || took <= longestSilence || took > longestSilence+slowestLookDelay {
			t.Errorf("err=%v after %s", err, took)
		}
	})
}

func TestServerAgentUpgrade(t *testing.T) {
	t.Parallel()
	start := func(tb testing.TB, comesBackOn string) *computer {
		tb.Helper()
		d, org, c := startWithServers(tb)
		s := d.mustServer(tb, org, &deploykit.Server{Name: "nas", Status: deploykit.ServerRunning})
		d.mustJoin(tb, s.ID, "0.4.0")
		d.agents.UpgradeFn = func(context.Context, deploykit.OrganizationID, deploykit.ServerID) error {
			d.mustJoin(tb, s.ID, comesBackOn)
			return nil
		}
		return c
	}

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		c := start(t, agentRelease)
		c.mustRun(t, "✓ nas runs agent 0.5.0\n", "server", "agent", "upgrade", "nas")
		c.mustRun(t, "✓ nas already runs agent 0.5.0\n", "server", "agent", "upgrade", "nas")
	})

	t.Run("ErrRolledBack", func(t *testing.T) {
		t.Parallel()
		start(t, "0.4.0").mustFail(t, "The new agent on nas didn't work, so it went back to 0.4.0", "server", "agent", "upgrade", "nas")
	})
}

func TestOrganizations(t *testing.T) {
	t.Parallel()
	d, jo, c := startWithServers(t)
	c.mustRun(t, "● Jo  "+jo.ID.String()+"\n", "org")
	c.mustRun(t, "There are no servers yet\nRun  deployctl server create\n", "server")

	acme := d.mustOrganization(t, "Acme Inc")
	d.mustServer(t, acme, &deploykit.Server{Name: "nas", Status: deploykit.ServerRunning})
	c.mustFail(t, "Choose the one to use, or name it with --org\n  Run  deployctl org use <name>\n", "server")
	c.mustFail(t, "Run  deployctl org use <name> --context default\n", "server", "--context", "default")
	c.mustFail(t, "Run  deployctl org --context default\n", "server", "--context", "default", "--org", "Nope")
	c.mustFail(t, "Flags go after the command\n  Put them at the end\n", "org", "--context", "default", "use", "Jo")
	c.mustFail(t, "--org is empty", "server", "--org", "")
	c.mustRun(t, "  Jo        "+jo.ID.String()+"\n  Acme Inc  "+acme.ID.String()+"\n", "org")

	c.mustFail(t, "There is no server \"nas\" in Jo\n  Run  deployctl server --org Jo\n", "server", "show", "nas", "--org", "Jo")
	c.mustFail(t, "Run  deployctl server --org "+acme.ID.String()+"\n", "server", "show", "web", "--org", "Acme Inc")
	c.mustFail(t, `You aren't in an organization "Nope"`, "server", "--org", "Nope")
	inTerminal := c.with("DEPLOYCTL_ORG", acme.ID.String())
	inTerminal.mustRun(t, "  nas  Waiting for the agent  no address  your own server\n", "server")

	c.mustRun(t, "✓ Now using organization Acme Inc\n", "org", "use", "Acme Inc")
	c.mustRun(t, "  nas  Waiting for the agent  no address  your own server\n", "server")
	c.mustRun(t, "There are no servers in Jo yet\nRun  deployctl server create --org Jo\n", "server", "--org", "Jo")
	c.mustFail(t, "This removes nas in Acme Inc from deploykit", "server", "delete", "nas")

	c.mustLogInWithToken(t, d.mustToken(t), d.url)
	c.mustRun(t, "  nas  Waiting for the agent  no address  your own server\n", "server")

	if err := d.organizations.DeleteOrganization(t.Context(), d.mustOrganization(t, "Gone").ID); err != nil {
		t.Fatal(err)
	}
	d.mustOrganization(t, "Jo")
	c.mustFail(t, `You're in 2 organizations named "Jo"`, "org", "use", "Jo")

	ci := (&computer{}).with("DEPLOYCTL_URL", d.url).with("DEPLOYCTL_TOKEN", d.mustToken(t))
	ci.mustFail(t, "Name one with --org or DEPLOYCTL_ORG\n", "server")
	ci.with("DEPLOYCTL_ORG", "Acme Inc").mustRun(t, "  nas  Waiting for the agent  no address  your own server\n", "server")
	ci.mustFail(t, "Unset both first", "org", "use", "Acme Inc")
}

func TestOrganizations_SavedOneIsGone(t *testing.T) {
	t.Parallel()
	d, _, c := startWithServers(t)
	gone := d.mustOrganization(t, "Gone")
	c.mustRun(t, "✓ Now using organization Gone\n", "org", "use", "Gone")
	if err := d.organizations.DeleteOrganization(t.Context(), gone.ID); err != nil {
		t.Fatal(err)
	}
	c.mustFail(t, "You're no longer in the organization this login uses", "server")
	c.mustRun(t, "✓ Now using organization Jo\n", "org", "use", "Jo")
	c.mustRun(t, "There are no servers yet\nRun  deployctl server create\n", "server")
}
