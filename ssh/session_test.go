package ssh

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/ssh"

	"github.com/deploykitdev/deploykit"
)

func TestAgentService_ReadyAfterWorker(t *testing.T) {
	t.Parallel()
	t.Run("LeavesCreating", func(t *testing.T) {
		st := newStore()
		d := newDeploykit(t, st, deploykit.Keyring{Current: deploykit.NewKey()})
		srv, join := d.newServer(t, &deploykit.Server{Status: deploykit.ServerCreating})
		newAgent(t, join, nil).run(t)
		waitFor(t, "a session", func() bool { return !st.server(srv.ID).ConnectedAt.IsZero() })
		if got := st.server(srv.ID).Status; got != deploykit.ServerCreating {
			t.Fatalf("Status=%q, want %q", got, deploykit.ServerCreating)
		}
	})

	t.Run("ReadyIfRunningMeanwhile", func(t *testing.T) {
		st := newStore()
		d := newDeploykit(t, st, deploykit.Keyring{Current: deploykit.NewKey()})
		srv, join := d.newServer(t, &deploykit.Server{Status: deploykit.ServerCreating})
		st.mu.Lock()
		st.beforeUpdate = func(s *deploykit.Server, upd deploykit.ServerUpdate) {
			if upd.ConnectedAt != nil && !upd.ConnectedAt.IsZero() && s.Status == deploykit.ServerCreating {
				s.Status = deploykit.ServerRunning
			}
		}
		st.mu.Unlock()
		newAgent(t, join, nil).run(t)
		waitFor(t, "ready", func() bool { return st.server(srv.ID).Status == deploykit.ServerReady })
	})
}

func TestAgentService_Ops(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	srv, join := d.newServer(t, nil)
	a := newAgent(t, join, nil)
	a.run(t)
	waitFor(t, "the session to be recorded", func() bool { return !d.st.server(srv.ID).ConnectedAt.IsZero() })
	ctx := context.Background()

	got := d.st.server(srv.ID)
	if got.AgentKey == "" || got.JoinNonce != nil {
		t.Fatalf("after enrolling: agent key %q, nonce %v; want a key and no nonce", got.AgentKey, got.JoinNonce)
	}
	if got.ConnectedAt.IsZero() || got.Via != deploykit.CarrierDirect || got.AgentVersion != "0.0.1-test" || got.Status != deploykit.ServerReady {
		t.Errorf("the session recorded %v via %q, version %q, status %q", got.ConnectedAt, got.Via, got.AgentVersion, got.Status)
	}

	t.Run("Info", func(t *testing.T) {
		info, err := d.Info(ctx, org, srv.ID)
		if err != nil || info.AgentVersion != "0.0.1-test" || info.Hostname != "test" || info.Protocol != protocol {
			t.Fatalf("info: %+v, %v", info, err)
		}
		if len(info.Carriers) != 3 || !info.Carriers[0].Available || info.Carriers[1].Problem == nil {
			t.Errorf("carriers: %+v, want direct available and ssh not installed", info.Carriers)
		}
	})
	t.Run("Exec", func(t *testing.T) {
		var out, errOut strings.Builder
		code, err := d.Exec(ctx, org, srv.ID, []string{"sh", "-c", "echo hi; echo oops >&2; exit 3"}, &out, &errOut)
		if err != nil || code != 3 || out.String() != "hi\n" || errOut.String() != "oops\n" {
			t.Fatalf("exec: %q, %q, %d, %v", out.String(), errOut.String(), code, err)
		}
	})
	t.Run("ErrExecRefused", func(t *testing.T) {
		_, err := d.Exec(ctx, org, srv.ID, nil, io.Discard, io.Discard)
		if !errors.Is(err, errExecRefused) {
			t.Fatalf("an empty command: %v, want errExecRefused", err)
		}
	})
	t.Run("Put", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "f")
		b := []byte("contents")
		if err := d.Put(ctx, org, srv.ID, &deploykit.Upload{Path: path, Mode: 0o600, Size: int64(len(b)), SHA256: sha256Hex(b), Body: bytes.NewReader(b)}); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(path); string(got) != "contents" {
			t.Errorf("the file holds %q", got)
		}
	})
	t.Run("ErrPutRefused", func(t *testing.T) {
		b := []byte("contents")
		err := d.Put(ctx, org, srv.ID, &deploykit.Upload{Path: filepath.Join(t.TempDir(), "f"), Size: int64(len(b)), SHA256: sha256Hex([]byte("other")), Body: bytes.NewReader(b)})
		if !errors.Is(err, errPutRefused) {
			t.Fatalf("a mismatched file: %v, want errPutRefused", err)
		}
	})
	t.Run("ErrNotFoundInAnotherOrganization", func(t *testing.T) {
		if _, err := d.Info(ctx, other, srv.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("info under another organization: %v, want ENOTFOUND", err)
		}
	})
	t.Run("ErrUnknownOp", func(t *testing.T) {
		err := refusal(d.current(srv.ID).call(ctx, "frobnicate", nil, nil, nil, nil, nil), nil)
		if !errors.Is(err, errAgentTooOld) {
			t.Fatalf("unknown op: %v, want errAgentTooOld", err)
		}
	})
	t.Run("Disconnected", func(t *testing.T) {
		ended := d.current(srv.ID)
		d.Disconnect(org, srv.ID)
		waitFor(t, "a session again", func() bool { s := d.current(srv.ID); return s != nil && s != ended })
	})
}

func TestAgentService_Open(t *testing.T) {
	t.Parallel()
	t.Run("ClearsSessionsLeftByACrash", func(t *testing.T) {
		st, keys := newStore(), deploykit.Keyring{Current: deploykit.NewKey()}
		d := newDeploykit(t, st, keys)
		srv, _ := d.newServer(t, nil)
		now := time.Now()
		d.st.UpdateServer(context.Background(), org, srv.ID, deploykit.ServerUpdate{ConnectedAt: &now})
		d.stop()
		newDeploykit(t, st, keys)
		if got := st.server(srv.ID).ConnectedAt; !got.IsZero() {
			t.Errorf("after a restart the server is still connected since %v", got)
		}
	})
}

func TestJoinToken(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	ctx := context.Background()

	t.Run("SingleUse", func(t *testing.T) {
		_, join := d.newServer(t, nil)
		if err := newAgent(t, join, nil).check(ctx, d.url); err != nil {
			t.Fatalf("first use: %v", err)
		}
		if err := newAgent(t, join, nil).check(ctx, d.url); err == nil {
			t.Fatal("a second agent joined with a spent token")
		}
	})
	t.Run("ErasedOnceAccepted", func(t *testing.T) {
		_, join := d.newServer(t, nil)
		a := newAgent(t, join, nil)
		a.run(t)
		waitFor(t, "the token to be erased", func() bool {
			cfg, err := loadConfig(a.paths.Config)
			return err == nil && cfg.Token == ""
		})
	})
	t.Run("Expired", func(t *testing.T) {
		_, join := d.newServer(t, &deploykit.Server{JoinExpiresAt: time.Now().Add(-time.Second)})
		if err := newAgent(t, join, nil).check(ctx, d.url); err == nil {
			t.Fatal("joined with an expired token")
		}
	})
	t.Run("ReissueKillsOldTokenAndAgent", func(t *testing.T) {
		srv, oldJoin := d.newServer(t, nil)
		enrolled := newAgent(t, oldJoin, nil)
		if err := enrolled.check(ctx, d.url); err != nil {
			t.Fatal(err)
		}
		srv, err := d.ReissueJoin(ctx, org, srv.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := enrolled.check(ctx, d.url); err == nil {
			t.Fatal("the agent enrolled before the reissue still connects")
		}
		in, err := d.Install(srv, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := newAgent(t, oldJoin, nil).check(ctx, d.url); err == nil {
			t.Fatal("the old token still joins")
		}
		if err := newAgent(t, in.Join, nil).check(ctx, d.url); err != nil {
			t.Fatalf("the new token: %v", err)
		}
	})
	t.Run("AnotherServersToken", func(t *testing.T) {
		_, joinA := d.newServer(t, nil)
		b, _ := d.newServer(t, nil)
		j, err := decodeJoin(joinA)
		if err != nil {
			t.Fatal(err)
		}
		j.ServerID = b.ID.String()
		if err := newAgent(t, j.encode(), nil).check(ctx, d.url); err == nil {
			t.Fatal("one server's token enrolled another")
		}
	})
}

func TestAgent_ImpostorNeverSeesTheToken(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	_, join := d.newServer(t, nil)

	var sawPassword, sawKey atomic.Bool
	impostor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		conn := websocket.NetConn(context.Background(), ws, websocket.MessageBinary)
		if _, err := readPreamble(conn); err != nil {
			return
		}
		cfg := &ssh.ServerConfig{
			PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) {
				sawKey.Store(true)
				return nil, errors.New("no")
			},
			PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
				sawPassword.Store(true)
				return nil, errors.New("no")
			},
		}
		cfg.AddHostKey(newKeyPair(deploykit.NewKey()).session)
		ssh.NewServerConn(conn, cfg)
	}))
	defer impostor.Close()
	err := newAgent(t, join, nil).check(context.Background(), impostor.URL)
	if !errors.Is(err, errWrongDeploykit) {
		t.Fatalf("against an impostor: %v, want errWrongDeploykit", err)
	}
	if sawPassword.Load() || sawKey.Load() {
		t.Fatalf("the impostor saw a credential: password %v, key %v", sawPassword.Load(), sawKey.Load())
	}
}

func TestAgentService_CarriedStreamIsBoundToItsServer(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	srvA, _ := d.newServer(t, nil)
	srvB, joinB := d.newServer(t, nil)
	port := freePort(t)
	b := newAgent(t, joinB, func(c *config) { c.URL, c.Listen = "", "127.0.0.1:"+strconv.Itoa(port) })
	d.enroll(t, srvB, b)
	b.run(t)
	waitFor(t, "B to listen", func() bool { return dialable(port) })

	srvA = d.st.server(srvA.ID)
	srvA.IPv4, srvA.ListenPort = loopback, port
	if err := d.dial(srvA, deploykit.CarrierListen); err == nil {
		t.Fatal("B's agent answered a hello for A")
	}

	relay, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer relay.Close()
	go func() {
		in, err := relay.Accept()
		if err != nil {
			return
		}
		defer in.Close()
		readListenHello(in, srvA.ID.String())
		out, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			return
		}
		defer out.Close()
		io.WriteString(out, listenHello(srvB.ID.String()))
		go func() {
			io.Copy(out, in)
			out.Close()
		}()
		io.Copy(in, out)
	}()
	srvA.ListenPort = relay.Addr().(*net.TCPAddr).Port
	err = d.dial(srvA, deploykit.CarrierListen)
	if err == nil || !strings.Contains(err.Error(), "claims to be") {
		t.Fatalf("a relay from A's address reached B: %v", err)
	}
	if d.status(org, srvA.ID).Connected || d.status(org, srvB.ID).Connected {
		t.Fatal("a session came up")
	}
}

func TestAgent_HandshakeTimeout(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		a := newAgent(t, join{ServerID: "srv_a", Pins: []pin{{ID: "k1", Session: keyA, Tunnel: keyB}}}.encode(), nil)
		if err := a.load(t.Context()); err != nil {
			t.Fatal(err)
		}
		a.HandshakeTimeout = 15 * time.Second
		conn, silent := bufferedPipe()
		defer silent.Close()

		t0 := time.Now()
		if err := a.establish(conn, deploykit.CarrierDirect); err == nil {
			t.Fatal("a handshake with a silent peer succeeded")
		}
		if took := time.Since(t0); took != a.HandshakeTimeout {
			t.Errorf("the agent waited %s for a silent peer, want %s", took, a.HandshakeTimeout)
		}
	})
}

func TestAgentService_NewestSessionWins(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	port := freePort(t)
	srv, join := d.newServer(t, nil)
	a := newAgent(t, join, func(c *config) { c.Listen = "127.0.0.1:" + strconv.Itoa(port) })
	a.run(t)
	waitFor(t, "a direct session", func() bool { return d.status(org, srv.ID).Via == deploykit.CarrierDirect })
	direct := d.current(srv.ID)
	waitFor(t, "the listen port", func() bool { return dialable(port) })
	srv = d.st.server(srv.ID)
	srv.IPv4, srv.ListenPort = loopback, port
	go d.dial(srv, deploykit.CarrierListen)
	waitFor(t, "the listen session", func() bool { return d.status(org, srv.ID).Via == deploykit.CarrierListen })
	await(t, "the direct session to end", direct.ctx.Done())
	waitFor(t, "the listen session to be recorded", func() bool { return d.st.server(srv.ID).Via == deploykit.CarrierListen })
	const longerThanTheAgentsFirstBackoff = time.Second
	time.Sleep(longerThanTheAgentsFirstBackoff)
	if st := d.status(org, srv.ID); st.Via != deploykit.CarrierListen {
		t.Fatalf("after %s the session is %+v, want it still on listen", longerThanTheAgentsFirstBackoff, st)
	}
	if via := d.st.server(srv.ID).Via; via != deploykit.CarrierListen {
		t.Errorf("the server records its session via %q", via)
	}
}

func TestAgentService_ErrMajor(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	srv, _ := d.newServer(t, nil)
	c, s := net.Pipe()
	go d.serveListen(s, srv.ID)
	io.WriteString(c, "deploykit-agent/2 "+srv.ID.String()+" 0000\n")
	b, _ := io.ReadAll(c)
	if !strings.Contains(string(b), "unsupported protocol deploykit-agent/2") {
		t.Fatalf("deploykit answered %q", b)
	}
}

func TestAgentService_StatusAndDisconnectAreScopedToTheOrganization(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	srv, join := d.newServer(t, nil)
	newAgent(t, join, nil).run(t)
	waitFor(t, "a session", func() bool { return d.status(org, srv.ID).Connected })
	if d.status(other, srv.ID).Connected {
		t.Error("another organization sees the server's session")
	}
	if d.status(deploykit.OrganizationID{}, srv.ID).Connected {
		t.Error("the zero organization sees the server's session")
	}
	sess := d.current(srv.ID)
	d.Disconnect(other, srv.ID)
	d.Disconnect(deploykit.OrganizationID{}, srv.ID)
	if err := sess.call(context.Background(), opInfo, nil, nil, nil, nil, nil); err != nil {
		t.Errorf("another organization's Disconnect closed the session: %v", err)
	}
}

func strangerStreams(t *testing.T, d *testDeploykit, client string, n int) {
	t.Helper()
	ctx := context.Background()
	wsURL := "ws" + strings.TrimPrefix(d.url, "http") + connectPath
	opts := &websocket.DialOptions{HTTPHeader: http.Header{testClientHeader: {client}}}
	for range n {
		ws, _, err := websocket.Dial(ctx, wsURL, opts)
		if err != nil {
			continue
		}
		t.Cleanup(func() { ws.CloseNow() })
	}
}

func TestAgentService_IdleStreamsDontStarveHandshakes(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	_, join := d.newServer(t, nil)
	strangerStreams(t, d, "198.51.100.7", maxClientHandshakes+8)
	d.mu.Lock()
	held := d.handshaking["198.51.100.7"]
	d.mu.Unlock()
	if held != maxClientHandshakes {
		t.Errorf("one client holds %d handshake slots, want %d", held, maxClientHandshakes)
	}
	if err := newAgent(t, join, nil).check(context.Background(), d.url); err != nil {
		t.Errorf("a stranger's idle streams keep a real agent out: %v", err)
	}
}

func TestAgentService_StreamsNamingAServerDontKeepItsAgentOut(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	srv, join := d.newServer(t, nil)
	var held heldStreams
	defer held.close()
	strangerInHandshake := func() {
		if err := held.open(d, "198.51.100.10", srv.ID); err != nil {
			t.Errorf("a stranger's stream naming the server: %v", err)
		}
	}
	strangerInHandshake()

	a := newAgent(t, join, nil)
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := (&net.Dialer{}).DialContext(ctx, network, addr)
		return &hookedConn{Conn: c, beforeRead: strangerInHandshake}, err
	}
	a.HTTPClient = &http.Client{Transport: tr}
	if err := a.check(context.Background(), d.url); err != nil {
		t.Errorf("streams naming the server keep its agent out: %v", err)
	}
	if n := held.count(); n < 3 {
		t.Errorf("%d streams named the server, want some during its agent's handshake", n)
	}
}

type heldStreams struct {
	mu      sync.Mutex
	streams []*websocket.Conn
}

func (h *heldStreams) open(d *testDeploykit, client string, id deploykit.ServerID) error {
	ctx := context.Background()
	wsURL := "ws" + strings.TrimPrefix(d.url, "http") + connectPath
	ws, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPHeader: http.Header{testClientHeader: {client}}})
	if err != nil {
		return err
	}
	h.mu.Lock()
	h.streams = append(h.streams, ws)
	h.mu.Unlock()
	pre := preamble{Major: major, ServerID: id.String(), KeyID: "x"}.String()
	if err := ws.Write(ctx, websocket.MessageBinary, []byte(pre)); err != nil {
		return err
	}
	_, _, err = ws.Read(ctx)
	return err
}

func (h *heldStreams) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.streams)
}

func (h *heldStreams) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, ws := range h.streams {
		ws.CloseNow()
	}
}

type hookedConn struct {
	net.Conn
	beforeRead func()
}

func (c *hookedConn) Read(b []byte) (int, error) {
	c.beforeRead()
	return c.Conn.Read(b)
}

func TestAgentService_IdleStreamsForManyServersDontStarveOthers(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	ctx := context.Background()
	wsURL := "ws" + strings.TrimPrefix(d.url, "http") + connectPath
	for range 32 {
		own, _ := d.newServer(t, nil)
		pre := preamble{Major: major, ServerID: own.ID.String(), KeyID: "x"}.String()
		for range 2 {
			ws, _, err := websocket.Dial(ctx, wsURL, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer ws.CloseNow()
			io.WriteString(websocket.NetConn(ctx, ws, websocket.MessageBinary), pre)
		}
	}
	_, join := d.newServer(t, nil)
	if err := newAgent(t, join, nil).check(ctx, d.url); err != nil {
		t.Errorf("idle streams naming 32 other servers keep a real agent out: %v", err)
	}
}

// blockingSigner holds the agent's signature until gate closes, as an
// attacker's client may: x/crypto's server checks the key on the
// unsigned query and caches the answer for the signed request.
type blockingSigner struct {
	ssh.Signer
	queried chan struct{}
	gate    chan struct{}
	once    sync.Once
}

func (s *blockingSigner) Sign(r io.Reader, data []byte) (*ssh.Signature, error) {
	s.once.Do(func() { close(s.queried) })
	<-s.gate
	return s.Signer.Sign(r, data)
}

func TestAgentService_ReissueRevokesAHandshakeInFlight(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	srv, join := d.newServer(t, nil)
	ctx := context.Background()
	a := newAgent(t, join, nil)
	d.enroll(t, srv, a)
	signer := &blockingSigner{Signer: a.signer, queried: make(chan struct{}), gate: make(chan struct{})}
	a.signer = signer
	conn, err := a.dialDirect(ctx, d.url)
	if err != nil {
		t.Fatal(err)
	}
	handshake := make(chan struct{})
	go func() {
		defer close(handshake)
		a.establish(conn, deploykit.CarrierDirect)
	}()

	<-signer.queried
	if _, err := d.ReissueJoin(ctx, org, srv.ID); err != nil {
		t.Fatal(err)
	}
	close(signer.gate)
	<-handshake
	waitFor(t, "the forgotten agent's session to end", func() bool { return !a.live() })
	if d.status(org, srv.ID).Connected {
		t.Errorf("after ReissueJoin returned, the agent it forgot holds the server's session")
	}
	job := &deploykit.Job{ServerID: srv.ID, Argv: []string{"deploy", "--secret=s3cr3t"}}
	if err := d.StartJob(ctx, org, job); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if a.jobs.has(job.ID) {
		t.Errorf("the forgotten agent received a new job")
	}
}

type gatedConn struct {
	net.Conn
	gate   chan struct{}
	closed chan struct{}
	once   sync.Once
}

func (c *gatedConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	select {
	case <-c.gate:
		<-c.closed
		return 0, net.ErrClosed
	default:
		return n, err
	}
}

func (c *gatedConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return c.Conn.Close()
}

func TestAgentService_ClosingAnUnreadingPeerIsQuick(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		d := newDeploykitInMemory(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
		srv, join := d.newServer(t, nil)
		a := newAgent(t, join, nil)
		gate := make(chan struct{})
		first := make(chan *gatedConn, 1)
		tr := d.httpClient.Transport.(*http.Transport).Clone()
		dial := tr.DialContext
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			c, err := dial(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			gated := &gatedConn{Conn: c, gate: gate, closed: make(chan struct{})}
			select {
			case first <- gated:
			default:
			}
			return gated, nil
		}
		a.HTTPClient = &http.Client{Transport: tr}
		stop := a.run(t)
		waitFor(t, "a session", func() bool { return d.status(org, srv.ID).Connected })
		close(gate)
		t0 := time.Now()
		d.Disconnect(org, srv.ID)
		if took := time.Since(t0); took > 0 {
			t.Errorf("closing a session whose peer stopped reading took %s", took)
		}
		(<-first).Close()
		stop()
	})
}

func TestAgentService_TarpitServersDontStarveOthersDials(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	tarpit, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tarpit.Close()
	var held atomic.Int64
	go func() {
		for {
			c, err := tarpit.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				line, err := readLine(c)
				if err != nil {
					return
				}
				id := strings.TrimPrefix(line, "deploykit/1 ")
				io.WriteString(c, preamble{Major: major, ServerID: id, KeyID: "x"}.String())
				held.Add(1)
				io.Copy(io.Discard, c)
			}()
		}
	}()
	tarpitPort := tarpit.Addr().(*net.TCPAddr).Port
	const tarpits = 64
	for range tarpits {
		own, _ := d.newServer(t, nil)
		own = d.st.server(own.ID)
		own.IPv4, own.ListenPort = loopback, tarpitPort
		go d.dial(own, deploykit.CarrierListen)
	}
	waitFor(t, "every tarpit to hold a dial", func() bool { return held.Load() == tarpits })

	srv, join := d.newServer(t, nil)
	port := freePort(t)
	a := newAgent(t, join, func(c *config) { c.URL, c.Listen = "", "127.0.0.1:"+strconv.Itoa(port) })
	d.enroll(t, srv, a)
	a.run(t)
	waitFor(t, "the listen port", func() bool { return dialable(port) })
	srv = d.st.server(srv.ID)
	srv.IPv4, srv.ListenPort = loopback, port
	go d.dial(srv, deploykit.CarrierListen)
	waitFor(t, "the listen session", func() bool { return d.status(org, srv.ID).Connected })
}

func TestAgentService_RefusingAnUnreadingStreamIsQuick(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		d := newDeploykitInMemory(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
		const stranger = "198.51.100.8"
		slots := func() int {
			d.mu.Lock()
			defer d.mu.Unlock()
			return d.handshaking[stranger]
		}
		ctx := context.Background()
		wsURL := "ws" + strings.TrimPrefix(d.url, "http") + connectPath
		ws, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPClient: d.httpClient, HTTPHeader: http.Header{testClientHeader: {stranger}}})
		if err != nil {
			t.Fatal(err)
		}
		defer ws.CloseNow()
		synctest.Wait()
		if n := slots(); n != 1 {
			t.Fatalf("a stranger's stream holds %d handshake slots, want 1", n)
		}
		t0 := time.Now()
		if err := ws.Write(ctx, websocket.MessageBinary, []byte("not a preamble\n")); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "the stranger's handshake slot to be free", func() bool {
			synctest.Wait()
			return slots() == 0
		})
		if took := time.Since(t0); took > 0 {
			t.Errorf("refusing a stream whose peer reads nothing took %s", took)
		}
	})
}

type pipeChannel struct {
	ssh.Channel
	net.Conn
}

func (p pipeChannel) Read(b []byte) (int, error)  { return p.Conn.Read(b) }
func (p pipeChannel) Write(b []byte) (int, error) { return p.Conn.Write(b) }
func (p pipeChannel) Close() error                { return p.Conn.Close() }

func TestAgentService_CarrierReportsAreThrottled(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	d.carrierWriteInterval = time.Hour
	srv, _ := d.newServer(t, nil)
	sess := &session{serverID: srv.ID, orgID: org, via: deploykit.CarrierDirect}
	agentEnd, ours := net.Pipe()
	done := make(chan struct{})
	go func() {
		d.readEvents(sess, pipeChannel{Conn: ours})
		close(done)
	}()
	before := d.st.carrierWriteCount()
	enc := json.NewEncoder(agentEnd)
	for i := range 100 {
		enc.Encode(event{Carriers: []carrier{
			{Name: "ssh", Problem: []string{problemPubkeyOff, problemAllowUsers}[i%2]},
			{Name: "ssh", Problem: problemDenyUsers},
			{Name: "made-up", Problem: "x"},
			{Name: "listen", Available: true},
		}})
	}
	agentEnd.Close()
	<-done
	if n := d.st.carrierWriteCount() - before; n != 2 {
		t.Fatalf("100 reports made %d writes, want the first and the last", n)
	}
	got := d.st.server(srv.ID).Carriers
	if len(got) != 3 || got[0].Carrier != deploykit.CarrierDirect || !got[0].Available ||
		got[1].Problem == nil || got[1].Problem.Text != carrierProblem(problemAllowUsers).Text || !got[2].Available {
		t.Fatalf("carriers stored last: %+v", got)
	}
}

func TestAgentService_Put_RefusedBeforeTheBodyIsRead(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	srv, join := d.newServer(t, nil)
	a := newAgent(t, join, nil)
	a.machine.putErr = func(string) error { return deploykit.Errorf(deploykit.EINVALID, "refused") }
	a.run(t)
	waitFor(t, "a session", func() bool { return d.status(org, srv.ID).Connected })
	b := bytes.Repeat([]byte("x"), 8<<20)
	err := d.Put(context.Background(), org, srv.ID, &deploykit.Upload{Path: "/refused", Size: int64(len(b)), SHA256: sha256Hex(b), Body: bytes.NewReader(b)})
	if !errors.Is(err, errPutRefused) {
		t.Fatalf("put: %v, want errPutRefused", err)
	}
}

func TestAgentService_ServerStaysReadyWhenItsSessionEnds(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	srv, join := d.newServer(t, nil)
	stop := newAgent(t, join, nil).run(t)
	waitFor(t, "ready", func() bool { return d.st.server(srv.ID).Status == deploykit.ServerReady })
	stop()
	waitFor(t, "the session to end", func() bool { return d.st.server(srv.ID).ConnectedAt.IsZero() })
	if got := d.st.server(srv.ID).Status; got != deploykit.ServerReady {
		t.Fatalf("Status=%q once its agent left, want %q", got, deploykit.ServerReady)
	}
}

func TestAgentService_ClientPastItsLimitIsRefusedBeforeTheUpgrade(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	const stranger = "198.51.100.9"
	for range maxClientHandshakes {
		release, err := d.clientSlot(stranger)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
	}
	wsURL := "ws" + strings.TrimPrefix(d.url, "http") + connectPath
	ws, resp, err := websocket.Dial(context.Background(), wsURL, &websocket.DialOptions{HTTPHeader: http.Header{testClientHeader: {stranger}}})
	if err == nil {
		ws.CloseNow()
		t.Fatal("a client past its limit was upgraded to a WebSocket")
	}
	if resp == nil || resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("a client past its limit got %v, %v; want 429", resp, err)
	}
}

func TestAgentService_SSHSessionOverAHostKeyTheAgentDoesntReportIsClosed(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	ctx := context.Background()
	srv, join := d.newServer(t, nil)
	newAgent(t, join, nil).run(t)
	waitFor(t, "a session", func() bool { return d.status(org, srv.ID).Connected })
	live := d.current(srv.ID)
	reported := authorizedKey(newKeyPair(deploykit.NewKey()).session.PublicKey())
	interceptor := authorizedKey(newKeyPair(deploykit.NewKey()).session.PublicKey())

	d.checkSSHHostKey(ctx, live, []string{reported})
	d.checkSSHHostKey(ctx, &session{serverID: srv.ID, orgID: org, via: deploykit.CarrierSSH, sshHostKey: reported, conn: live.conn}, []string{reported})
	if err := live.call(ctx, opInfo, nil, nil, nil, nil, nil); err != nil {
		t.Fatalf("a session was closed though its sshd, if any, is the server's: %v", err)
	}

	d.checkSSHHostKey(ctx, &session{serverID: srv.ID, orgID: org, via: deploykit.CarrierSSH, sshHostKey: interceptor, conn: live.conn}, []string{reported})
	await(t, "the end of a session carried over sshd with a host key the agent doesn't report", live.ctx.Done())
	if got := d.st.server(srv.ID); got.SSHHostKey != reported {
		t.Errorf("deploykit trusts %q, want the reported key", got.SSHHostKey)
	}
}

func TestAgentService_ServerIsConnectedOnlyOnceItsPinsAreSettled(t *testing.T) {
	t.Parallel()
	st := newStore()
	k1, k2 := deploykit.NewKey(), deploykit.NewKey()
	d := newDeploykit(t, st, deploykit.Keyring{Current: k2, Previous: []deploykit.Key{k1}})
	srv, join := d.newServer(t, nil)
	a := newAgent(t, join, nil)
	if got := a.pins(t); !slices.Equal(got, []string{k2.ID()}) {
		t.Fatalf("the install pins %v, want k2 alone", got)
	}
	var pinsWhenConnected []string
	st.mu.Lock()
	st.beforeUpdate = func(_ *deploykit.Server, upd deploykit.ServerUpdate) {
		if upd.ConnectedAt != nil && !upd.ConnectedAt.IsZero() && pinsWhenConnected == nil {
			cfg, err := loadConfig(a.paths.Config)
			if err == nil {
				pinsWhenConnected = pinIDs(cfg.Pins)
			}
		}
	}
	st.mu.Unlock()
	a.run(t)
	waitFor(t, "the session to be recorded", func() bool { return !st.server(srv.ID).ConnectedAt.IsZero() })
	st.mu.Lock()
	got := pinsWhenConnected
	st.mu.Unlock()
	if !slices.Equal(got, []string{k2.ID(), k1.ID()}) {
		t.Fatalf("the server was shown connected while its agent pinned %v, want deploykit's keyring %v", got, []string{k2.ID(), k1.ID()})
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestAgentService_RefusalLogNamesThePreamblesServer(t *testing.T) {
	t.Parallel()
	st := newStore()
	var logs syncBuffer
	s := newTestService(t, st, deploykit.Keyring{Current: deploykit.NewKey()})
	s.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	if err := s.Open(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	srv := &deploykit.Server{Name: "web-1"}
	if err := s.CreateServer(context.Background(), org, srv); err != nil {
		t.Fatal(err)
	}

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		if ours, err := l.Accept(); err == nil {
			s.serveListen(ours, srv.ID)
		}
	}()
	agentEnd, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(agentEnd, preamble{Major: major, ServerID: srv.ID.String(), KeyID: "x"}.String())
	_, _, _, err = ssh.NewClientConn(agentEnd, "deploykit", &ssh.ClientConfig{
		User:            "chosen-by-the-peer",
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(newKeyPair(deploykit.NewKey()).tunnel)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	})
	if err == nil {
		t.Fatal("a peer naming another SSH user was let in")
	}
	agentEnd.Close()
	<-done

	var refused string
	for line := range strings.SplitSeq(logs.String(), "\n") {
		if strings.Contains(line, "agent refused") {
			refused = line
		}
	}
	if !strings.Contains(refused, "server="+srv.ID.String()) || strings.Contains(refused, "chosen-by-the-peer") {
		t.Fatalf("the refusal was logged as %q, want it to name %s and not the peer's SSH user", refused, srv.ID)
	}
}

func TestAgent_DirectDialThatLandsDuringADialledSessionIsDropped(t *testing.T) {
	t.Parallel()
	d := newDialingDeploykit(t)
	port := freePort(t)
	srv, join := d.newServer(t, &deploykit.Server{ListenPort: port})

	var once sync.Once
	arrived, released := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(released) })
	sent := make(chan string, 1)
	held := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() { close(arrived) })
		<-released
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer ws.CloseNow()
		_, b, _ := ws.Read(r.Context())
		select {
		case sent <- string(b):
		default:
		}
	}))
	defer held.Close()
	defer release()

	a := newAgent(t, join, func(c *config) { c.URL, c.Listen = held.URL, "127.0.0.1:"+strconv.Itoa(port) })
	a.run(t)
	await(t, "the agent to dial", arrived)
	waitFor(t, "the listen port", func() bool { return dialable(port) })
	dialled := d.st.server(srv.ID)
	dialled.IPv4 = loopback
	go d.dial(dialled, deploykit.CarrierListen)
	waitFor(t, "the dialled session", func() bool { return d.status(org, srv.ID).Connected })
	release()

	if b := await(t, "the late dial to be used or closed", sent); b != "" {
		t.Fatalf("the agent began a second session on its late dial: %q", b)
	}
	if !d.status(org, srv.ID).Connected {
		t.Error("the dialled session ended")
	}
}

type slowToDescribe struct {
	*fakeMachine
	asked, answer chan struct{}
}

func (m slowToDescribe) Info(ctx context.Context) (*deploykit.AgentInfo, error) {
	close(m.asked)
	<-m.answer
	return m.fakeMachine.Info(ctx)
}

func TestAgentService_KnownAgentHoldsNoHandshakeSlot(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	_, join := d.newServer(t, nil)
	a := newAgent(t, join, nil)
	m := slowToDescribe{a.machine, make(chan struct{}), make(chan struct{})}
	a.Agent.machine = m
	a.run(t)
	<-m.asked
	d.mu.Lock()
	held := d.inbound
	d.mu.Unlock()
	close(m.answer)
	if held != 0 {
		t.Errorf("%d handshake slots are held by an agent that has proved who it is", held)
	}
}
