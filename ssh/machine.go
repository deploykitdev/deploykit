package ssh

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	mrand "math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/ssh"

	"github.com/deploykitdev/deploykit"
)

type Agent struct {
	paths   Paths
	version string
	machine deploykit.Machine
	jobs    deploykit.JobRunner
	updater deploykit.AgentUpdater
	metrics deploykit.MetricRecorder
	apps    deploykit.AppRunner

	baseline deploykit.BaselineRunner
	network  deploykit.NetworkRunner

	HTTPClient *http.Client

	HandshakeTimeout time.Duration

	Logger *slog.Logger

	listenHelloTimeout time.Duration

	signer   ssh.Signer
	upgraded chan struct{}
	upgrade  sync.Once

	mu        sync.Mutex
	cfg       *config
	sessions  map[*agentSession]struct{}
	serving   sync.WaitGroup
	changed   chan struct{}
	listenErr error
	directErr error
	confirmed bool

	carriersChanged chan struct{}
}

func NewAgent(paths Paths, version string, machine deploykit.Machine, jobs deploykit.JobRunner, updater deploykit.AgentUpdater, metrics deploykit.MetricRecorder, apps deploykit.AppRunner, baseline deploykit.BaselineRunner, network deploykit.NetworkRunner) *Agent {
	return &Agent{
		paths:            paths,
		version:          version,
		machine:          machine,
		jobs:             jobs,
		updater:          updater,
		metrics:          metrics,
		apps:             apps,
		baseline:         baseline,
		network:          network,
		HTTPClient:       &http.Client{},
		HandshakeTimeout: 15 * time.Second,
		Logger:           slog.New(slog.DiscardHandler),

		listenHelloTimeout: 5 * time.Second,

		upgraded:        make(chan struct{}),
		sessions:        map[*agentSession]struct{}{},
		changed:         make(chan struct{}),
		carriersChanged: make(chan struct{}, 1),
	}
}

var ErrUpgraded = errors.New("the agent was upgraded")

func (a *Agent) Run(ctx context.Context) error {
	if err := a.load(ctx); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cfg := a.config()
	a.Logger.Info("agent starting", "version", a.version, "server", cfg.ServerID, "url", cfg.URL, "listen", cfg.Listen, "pins", pinIDs(cfg.Pins))
	a.syncAuthorizedKeys(ctx)
	if err := a.syncRootKeys(ctx, cfg.Pins); err != nil {
		a.Logger.Error("replace deploykit's root key", "err", err)
	}
	var wg sync.WaitGroup
	if cfg.URL != "" {
		wg.Go(func() { a.dialLoop(ctx, cfg.URL) })
	}
	if a.paths.Bridge != "" {
		l, err := a.listenBridge()
		if err != nil {
			a.Logger.Error("ssh carrier: bridge socket", "err", err)
		} else {
			wg.Go(func() { a.accept(ctx, l, deploykit.CarrierSSH) })
		}
	}
	if cfg.Listen != "" {
		l, err := net.Listen("tcp", cfg.Listen)
		a.mu.Lock()
		a.listenErr = err
		a.mu.Unlock()
		if err != nil {
			a.Logger.Error("listen carrier", "err", err)
		} else {
			wg.Go(func() { a.accept(ctx, l, deploykit.CarrierListen) })
		}
	}
	var err error
	select {
	case <-ctx.Done():
	case <-a.upgraded:
		err = ErrUpgraded
	}
	cancel()
	a.closeSessions()
	wg.Wait()
	a.endSessions()
	return err
}

func (a *Agent) load(ctx context.Context) error {
	cfg, err := loadConfig(a.paths.Config)
	if err != nil {
		return err
	}
	signer, err := a.loadOrCreateKey(ctx)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg, a.signer = cfg, signer
	return nil
}

func (a *Agent) check(ctx context.Context, url string) error {
	if err := a.load(ctx); err != nil {
		return err
	}
	conn, err := a.dialDirect(ctx, url)
	if err != nil {
		return err
	}
	if err := a.establish(conn, deploykit.CarrierDirect); err != nil {
		return err
	}
	a.endSessions()
	return nil
}

func (a *Agent) config() config {
	a.mu.Lock()
	defer a.mu.Unlock()
	return *a.cfg
}

func (a *Agent) dialLoop(ctx context.Context, rawURL string) {
	const first, most = 500 * time.Millisecond, 5 * time.Second
	backoff := first
	for a.waitNoSession(ctx) {
		conn, err := a.dialDirect(ctx, rawURL)
		a.mu.Lock()
		flipped := (a.directErr == nil) != (err == nil)
		a.directErr = err
		a.mu.Unlock()
		if flipped {
			a.carrierChanged()
		}
		if err == nil && a.live() {
			conn.Close()
			continue
		}
		if err == nil {
			err = a.establish(conn, deploykit.CarrierDirect)
		}
		if err == nil {
			backoff = first
			continue
		}
		a.Logger.Info("direct: dial failed", "err", err, "retry", backoff)
		sleep(ctx, backoff+time.Duration(mrand.Int64N(int64(backoff/2))))
		backoff = min(backoff*2, most)
	}
}

func (a *Agent) carrierChanged() {
	select {
	case a.carriersChanged <- struct{}{}:
	default:
	}
}

func (a *Agent) dialDirect(ctx context.Context, rawURL string) (net.Conn, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	u.Scheme = strings.Replace(u.Scheme, "http", "ws", 1)
	u.Path = strings.TrimSuffix(u.Path, "/") + connectPath
	dctx, cancel := context.WithTimeout(ctx, a.HandshakeTimeout)
	defer cancel()
	ws, _, err := websocket.Dial(dctx, u.String(), &websocket.DialOptions{HTTPClient: a.HTTPClient})
	if err != nil {
		return nil, err
	}
	return websocket.NetConn(context.Background(), ws, websocket.MessageBinary), nil
}

func (a *Agent) listenBridge() (net.Listener, error) {
	dir := filepath.Dir(a.paths.Bridge)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	os.Remove(a.paths.Bridge)
	l, err := net.Listen("unix", a.paths.Bridge)
	if err != nil {
		return nil, err
	}
	g, err := user.LookupGroup(sshUser)
	if err != nil {
		return l, nil
	}
	gid, err := strconv.Atoi(g.Gid)
	if err != nil {
		l.Close()
		return nil, err
	}
	if err := restrictBridge(a.paths.Bridge, rootUID, gid); err != nil {
		l.Close()
		return nil, err
	}
	return l, nil
}

const rootUID = 0

func restrictBridge(socket string, uid, gid int) error {
	for path, mode := range map[string]os.FileMode{filepath.Dir(socket): 0o750, socket: 0o660} {
		if err := os.Chown(path, uid, gid); err != nil {
			return err
		}
		if err := os.Chmod(path, mode); err != nil {
			return err
		}
	}
	return nil
}

const (
	maxPending       = 64
	maxClientPending = 4
)

func (a *Agent) accept(ctx context.Context, l net.Listener, via deploykit.Carrier) {
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	var pending pendingConns
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		done := pending.add(conn)
		wg.Go(func() {
			defer done()
			if via == deploykit.CarrierListen && !a.listenHello(conn) {
				conn.Close()
				return
			}
			if err := a.establish(conn, via); err != nil {
				a.Logger.Info(string(via)+": refused", "client", peerClient(conn), "err", err)
			}
		})
	}
}

type pendingConns struct {
	mu    sync.Mutex
	conns []net.Conn
}

func (p *pendingConns) add(conn net.Conn) (done func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	from := peerClient(conn)
	var same []net.Conn
	for _, c := range p.conns {
		if peerClient(c) == from {
			same = append(same, c)
		}
	}
	if len(same) >= maxClientPending {
		p.evict(same[0])
	} else if len(p.conns) >= maxPending {
		p.evict(p.conns[0])
	}
	p.conns = append(p.conns, conn)
	return func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.conns = slices.DeleteFunc(p.conns, func(c net.Conn) bool { return c == conn })
	}
}

func (p *pendingConns) evict(c net.Conn) {
	c.Close()
	p.conns = slices.DeleteFunc(p.conns, func(o net.Conn) bool { return o == c })
}

func peerClient(c net.Conn) string {
	if c.RemoteAddr() == nil {
		return ""
	}
	return client(c.RemoteAddr().String())
}

func (a *Agent) listenHello(conn net.Conn) bool {
	conn.SetReadDeadline(time.Now().Add(min(a.HandshakeTimeout, a.listenHelloTimeout)))
	defer conn.SetReadDeadline(time.Time{})
	return readListenHello(conn, a.config().ServerID)
}

var errWrongDeploykit = errors.New("refusing deploykit: its host key is not one the agent pins")

func (a *Agent) establish(conn net.Conn, via deploykit.Carrier) error {
	timer := time.AfterFunc(a.HandshakeTimeout, func() { conn.Close() })
	defer timer.Stop()
	cfg := a.config()
	pre := preamble{Major: major, ServerID: cfg.ServerID, KeyID: cfg.Pins[0].ID}
	if _, err := io.WriteString(conn, pre.String()); err != nil {
		conn.Close()
		return err
	}
	auth := []ssh.AuthMethod{ssh.PublicKeys(a.signer)}
	if cfg.Token != "" {
		auth = append(auth, ssh.Password(cfg.Token))
	}
	var pinID string
	heard := newHeardConn(conn)
	sc, chans, reqs, err := ssh.NewClientConn(heard, "deploykit", &ssh.ClientConfig{
		User: cfg.ServerID,
		Auth: auth,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			for _, p := range cfg.Pins {
				if k, err := parseKey(p.Session); err == nil && sameKey(k, key) {
					pinID = p.ID
					return nil
				}
			}
			return errWrongDeploykit
		},
		HostKeyAlgorithms: []string{ssh.KeyAlgoED25519},
		ClientVersion:     "SSH-2.0-deploykit-agent_" + a.version,
	})
	if err != nil {
		conn.Close()
		return err
	}
	if !timer.Stop() {
		sc.Close()
		return errors.New("handshake timed out")
	}
	a.mu.Lock()
	if !slices.ContainsFunc(a.cfg.Pins, func(p pin) bool { return p.ID == pinID }) {
		a.mu.Unlock()
		sc.Close()
		return errors.New("the pin it matched was replaced during the handshake")
	}
	s := &agentSession{a: a, conn: sc, heard: heard, via: via, pinID: pinID, started: time.Now()}
	a.sessions[s] = struct{}{}
	a.signalLocked()
	a.mu.Unlock()
	a.Logger.Info("session up", "via", via)
	a.serving.Go(func() { s.serve(chans, reqs) })
	return nil
}

func (a *Agent) accepted() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	a.mu.Lock()
	if a.cfg.Token != "" {
		cfg := *a.cfg
		cfg.Token = ""
		if err := a.saveConfig(ctx, &cfg); err != nil {
			a.Logger.Error("erase the join token", "err", err)
		} else {
			a.cfg = &cfg
			a.Logger.Info("enrolled: join token erased")
		}
	}
	done := a.confirmed
	a.confirmed = true
	a.mu.Unlock()
	if !done {
		if err := a.updater.Confirm(); err != nil {
			a.Logger.Error("confirm the upgrade", "err", err)
		}
	}
}

func (a *Agent) removeSession(s *agentSession) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.sessions, s)
	a.signalLocked()
}

func (a *Agent) closeSessions() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for s := range a.sessions {
		s.conn.Close()
	}
}

func (a *Agent) endSessions() {
	a.closeSessions()
	a.serving.Wait()
}

func (a *Agent) signalLocked() {
	close(a.changed)
	a.changed = make(chan struct{})
}

func (a *Agent) live() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.sessions) > 0
}

func (a *Agent) waitNoSession(ctx context.Context) bool {
	for ctx.Err() == nil {
		a.mu.Lock()
		n, ch := len(a.sessions), a.changed
		a.mu.Unlock()
		if n == 0 {
			return true
		}
		select {
		case <-ctx.Done():
		case <-ch:
		}
	}
	return false
}

func (a *Agent) setPins(ctx context.Context, pins []pin) error {
	if len(pins) == 0 {
		return deploykit.Errorf(deploykit.EINVALID, "Give at least one key to trust.")
	}
	for _, p := range pins {
		if err := p.validate(); err != nil {
			return fmt.Errorf("%w: pin %s: %w", errBadPins, p.ID, err)
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	cfg := *a.cfg
	cfg.Pins = pins
	if err := a.saveConfig(ctx, &cfg); err != nil {
		return err
	}
	a.cfg = &cfg
	for s := range a.sessions {
		if !slices.ContainsFunc(pins, func(p pin) bool { return p.ID == s.pinID }) {
			a.Logger.Warn("closing a session under a key no longer pinned", "via", s.via, "key", s.pinID)
			s.conn.Close()
		}
	}
	return errors.Join(a.writeAuthorizedKeys(ctx, pins), a.syncRootKeys(ctx, pins))
}

var errBadPins = deploykit.Errorf(deploykit.EINVALID, "The keys to trust aren't valid.")

func (a *Agent) syncAuthorizedKeys(ctx context.Context) {
	if a.paths.AuthorizedKeys == "" {
		return
	}
	cfg := a.config()
	want, err := authorizedKeys(a.paths.Bin, cfg.Pins)
	if err != nil {
		return
	}
	if have, err := os.ReadFile(a.paths.AuthorizedKeys); err == nil && string(have) == want {
		return
	}
	if err := a.writeAuthorizedKeys(ctx, cfg.Pins); err != nil {
		a.Logger.Error("rewrite authorized_keys from the config", "err", err)
		return
	}
	a.Logger.Info("authorized_keys rewritten from the config", "pins", pinIDs(cfg.Pins))
}

func (a *Agent) carriers() []carrier {
	a.mu.Lock()
	cfg, directErr, listenErr := *a.cfg, a.directErr, a.listenErr
	a.mu.Unlock()
	direct := carrier{Name: string(deploykit.CarrierDirect), Available: cfg.URL != "" && directErr == nil}
	switch {
	case cfg.URL == "":
		direct.Problem = problemNoURL
	case directErr != nil:
		direct.Problem, direct.Detail = problemUnreachable, directErr.Error()
	}
	sshc := carrier{Name: string(deploykit.CarrierSSH)}
	if b, err := os.ReadFile(a.paths.SSHCarrier); err != nil {
		sshc.Problem = problemNotInstalled
	} else if state, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "unavailable "); ok {
		sshc.Problem, sshc.Detail, _ = strings.Cut(state, " ")
	} else {
		sshc.Available = strings.HasPrefix(state, "ok")
	}
	listen := carrier{Name: string(deploykit.CarrierListen), Available: cfg.Listen != "" && listenErr == nil}
	switch {
	case cfg.Listen == "":
		listen.Problem = problemNotConfigured
	case listenErr != nil:
		listen.Problem, listen.Detail = problemListenFailed, listenErr.Error()
	}
	return []carrier{direct, sshc, listen}
}

const (
	agentRestartWait   = 10 * time.Second
	bridgeDialInterval = 500 * time.Millisecond
)

func Bridge(socket string, stdin io.Reader, stdout io.Writer) error {
	var conn net.Conn
	var err error
	for range agentRestartWait / bridgeDialInterval {
		if conn, err = net.Dial("unix", socket); err == nil {
			break
		}
		time.Sleep(bridgeDialInterval)
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	done := make(chan struct{}, 2)
	go func() {
		io.Copy(conn, stdin)
		conn.(*net.UnixConn).CloseWrite()
		done <- struct{}{}
	}()
	go func() {
		io.Copy(stdout, conn)
		done <- struct{}{}
	}()
	<-done
	return nil
}
