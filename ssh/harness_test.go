package ssh

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
)

var loopback = netip.MustParseAddr("127.0.0.1")

var (
	org   = deploykit.NewID[deploykit.Organization](&deploykit.IDGenerator{}, time.Now())
	other = deploykit.NewID[deploykit.Organization](&deploykit.IDGenerator{}, time.Now())
)

const testClientHeader = "X-Test-Client"

const (
	hang      = 5 * time.Minute
	noTimeout = time.Hour
)

type testDeploykit struct {
	*AgentService
	st         *store
	url        string
	httpClient *http.Client
	stop       func()
}

func newTestService(t testing.TB, st *store, keys deploykit.Keyring) *AgentService {
	s := NewAgentService(keys, st, st, st, st)
	s.Keepalive, s.HandshakeTimeout = noTimeout, noTimeout
	s.dialTCP = func(ctx context.Context, ap netip.AddrPort) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", ap.String())
	}
	s.DialAfter = time.Hour
	s.Logger = testLogger(t)
	s.Builds = testBuilds()
	s.Version = "1.0.0"
	s.Client = func(r *http.Request) string {
		if c := r.Header.Get(testClientHeader); c != "" {
			return c
		}
		return client(r.RemoteAddr)
	}
	return s
}

func newDeploykit(t testing.TB, st *store, keys deploykit.Keyring) *testDeploykit {
	return newDeploykitAt(t, st, keys, "127.0.0.1:"+strconv.Itoa(freePort(t)))
}

func newDeploykitAt(t testing.TB, st *store, keys deploykit.Keyring, addr string) *testDeploykit {
	t.Helper()
	s := newTestService(t, st, keys)
	var l net.Listener
	waitFor(t, "deploykit's port", func() (listening bool) {
		var err error
		l, err = net.Listen("tcp", addr)
		return err == nil
	})
	return serveDeploykit(t, s, st, l, http.DefaultClient)
}

func newDeploykitInMemory(t testing.TB, st *store, keys deploykit.Keyring) *testDeploykit {
	t.Helper()
	return serveInMemory(t, newTestService(t, st, keys), st)
}

func serveInMemory(t testing.TB, s *AgentService, st *store) *testDeploykit {
	t.Helper()
	l := &memoryListener{conns: make(chan net.Conn), closed: make(chan struct{})}
	return serveDeploykit(t, s, st, l, &http.Client{Transport: &http.Transport{DialContext: l.dial}})
}

func serveDeploykit(t testing.TB, s *AgentService, st *store, l net.Listener, httpClient *http.Client) *testDeploykit {
	t.Helper()
	srv := &httptest.Server{Listener: l, Config: &http.Server{Handler: s.Handler()}}
	srv.Start()
	s.URL = srv.URL
	if err := s.Open(); err != nil {
		srv.Close()
		t.Fatal(err)
	}
	d := &testDeploykit{AgentService: s, st: st, url: srv.URL, httpClient: httpClient}
	var once sync.Once
	d.stop = func() {
		once.Do(func() {
			srv.CloseClientConnections()
			srv.Close()
			s.Close()
		})
	}
	t.Cleanup(d.stop)
	return d
}

type memoryListener struct {
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func (l *memoryListener) Addr() net.Addr { return addr("deploykit.test") }

func (l *memoryListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *memoryListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.conns:
		return conn, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *memoryListener) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	ours, theirs := bufferedPipe()
	select {
	case l.conns <- theirs:
		return ours, nil
	case <-l.closed:
		return nil, net.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func testBuilds() map[string]*io.SectionReader {
	build := "build " + runtime.GOARCH
	return map[string]*io.SectionReader{runtime.GOARCH: io.NewSectionReader(strings.NewReader(build), 0, int64(len(build)))}
}

func (d *testDeploykit) addr() string { return strings.TrimPrefix(d.url, "http://") }

func testLogger(t testing.TB) *slog.Logger {
	if testing.Verbose() {
		return slog.New(slog.NewTextHandler(os.Stderr, nil)).With("test", t.Name())
	}
	return slog.New(slog.DiscardHandler)
}

func (d *testDeploykit) newServer(t testing.TB, srv *deploykit.Server) (*deploykit.Server, string) {
	t.Helper()
	if srv == nil {
		srv = &deploykit.Server{}
	}
	srv.Name = "s" + strconv.FormatInt(time.Now().UnixNano(), 36)
	if err := d.CreateServer(context.Background(), org, srv); err != nil {
		t.Fatal(err)
	}
	in, err := d.Install(srv, "")
	if err != nil {
		t.Fatal(err)
	}
	return srv, in.Join
}

func (d *testDeploykit) enroll(t testing.TB, srv *deploykit.Server, a *testAgent) {
	t.Helper()
	ctx := context.Background()
	if err := a.load(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := d.st.EnrollAgent(ctx, org, srv.ID, d.st.server(srv.ID).JoinNonce, authorizedKey(a.signer.PublicKey()), d.Now()); err != nil {
		t.Fatal(err)
	}
}

type testAgent struct {
	*Agent
	paths   Paths
	machine *fakeMachine
	jobs    *fakeJobs
	updater *fakeUpdater
	metrics *fakeMetrics
	apps    *fakeApps

	baseline *fakeBaseline
	network  *fakeNetwork
}

func newAgent(t testing.TB, join string, edit func(*config)) *testAgent {
	t.Helper()
	dir := t.TempDir()
	return newAgentAt(t, Paths{
		Config:         filepath.Join(dir, "config.json"),
		Key:            filepath.Join(dir, "agent_key"),
		AuthorizedKeys: filepath.Join(dir, "authorized_keys"),
		SSHCarrier:     filepath.Join(dir, "ssh-carrier"),
		Bin:            "/usr/local/bin/deploykit-agent",
	}, join, edit)
}

func newAgentAt(t testing.TB, p Paths, join string, edit func(*config)) *testAgent {
	t.Helper()
	a := agentOn(t, p, &fakeMachine{}, newFakeJobs(), &fakeUpdater{})
	if err := a.Setup(context.Background(), join); err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		cfg, err := loadConfig(p.Config)
		if err != nil {
			t.Fatal(err)
		}
		edit(cfg)
		if err := a.saveConfig(context.Background(), cfg); err != nil {
			t.Fatal(err)
		}
	}
	return a
}

func agentOn(t testing.TB, p Paths, m *fakeMachine, j *fakeJobs, u *fakeUpdater) *testAgent {
	metrics, apps, baseline, network := &fakeMetrics{}, &fakeApps{}, &fakeBaseline{}, &fakeNetwork{}
	a := NewAgent(p, "0.0.1-test", m, j, u, metrics, apps, baseline, network)
	a.Logger = testLogger(t)
	a.HandshakeTimeout, a.listenHelloTimeout = noTimeout, noTimeout
	return &testAgent{Agent: a, paths: p, machine: m, jobs: j, updater: u, metrics: metrics, apps: apps, baseline: baseline, network: network}
}

func (a *testAgent) run(t testing.TB) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		a.Run(ctx)
		close(done)
	}()
	var once sync.Once
	stop = func() { once.Do(func() { cancel(); <-done }) }
	t.Cleanup(stop)
	return stop
}

func (a *testAgent) pins(t testing.TB) []string {
	t.Helper()
	cfg, err := loadConfig(a.paths.Config)
	if err != nil {
		t.Fatal(err)
	}
	return pinIDs(cfg.Pins)
}

func waitFor(t testing.TB, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(hang); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func await[T any](t testing.TB, what string, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(hang):
		t.Fatalf("timed out waiting for %s", what)
		panic("unreachable")
	}
}

func freePort(t testing.TB) int {
	t.Helper()
	var port int
	waitFor(t, "a free port", func() (ok bool) {
		port, ok = ports.next()
		return ok
	})
	waitFor(t, "a process forked meanwhile to let go of the port", func() bool { return !dialable(port) })
	return port
}

// The kernel gives outgoing connections ports from 32768 on Linux and
// 49152 on macOS (net.ipv4.ip_local_port_range, net.inet.ip.portrange.first).
const (
	firstTestPort = 20000
	testPorts     = 12000
	blockPorts    = 500
)

var ports portBlock

type portBlock struct {
	mu               sync.Mutex
	heldUntilExit    net.Listener
	first, handedOut int
}

func (b *portBlock) next() (port int, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.heldUntilExit == nil && !b.claimLocked() {
		return 0, false
	}
	for range blockPorts - 1 {
		port := b.first + 1 + b.handedOut%(blockPorts-1)
		b.handedOut++
		if l, err := listenLoopback(port); err == nil {
			l.Close()
			return port, true
		}
	}
	return 0, false
}

func (b *portBlock) claimLocked() bool {
	for first := firstTestPort; first < firstTestPort+testPorts; first += blockPorts {
		if l, err := listenLoopback(first); err == nil {
			b.heldUntilExit, b.first = l, first
			return true
		}
	}
	return false
}

func listenLoopback(port int) (net.Listener, error) {
	return net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
}

func dialable(port int) bool {
	c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err == nil {
		c.Close()
	}
	return err == nil
}

// shortDir is a temporary directory with a path short enough for a unix
// socket on macOS.
func shortDir(t testing.TB) string {
	dir, err := os.MkdirTemp("", "dk")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

type fakeMachine struct {
	mu    sync.Mutex
	execs [][]string

	putErr func(path string) error

	upkeep    *deploykit.Upkeep
	rebootErr error
	reboots   int
}

func (m *fakeMachine) Upkeep(context.Context) *deploykit.Upkeep { return m.upkeep }

func (m *fakeMachine) Reboot(context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rebootErr == nil {
		m.reboots++
	}
	return m.rebootErr
}

func (m *fakeMachine) rebootCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.reboots
}

func (m *fakeMachine) Info(context.Context) (*deploykit.AgentInfo, error) {
	return &deploykit.AgentInfo{Hostname: "test", OS: "Test OS", Kernel: "1.0", Arch: runtime.GOARCH}, nil
}

func (m *fakeMachine) Exec(ctx context.Context, argv []string, stdout, stderr io.Writer) (int, error) {
	m.mu.Lock()
	m.execs = append(m.execs, argv)
	m.mu.Unlock()
	if len(argv) == 0 {
		return 0, deploykit.Errorf(deploykit.EINVALID, "Give a command to run.")
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return 0, err
	}
	return cmd.ProcessState.ExitCode(), nil
}

func (m *fakeMachine) execCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.execs)
}

func (m *fakeMachine) Put(_ context.Context, u *deploykit.Upload) error {
	if m.putErr != nil {
		if err := m.putErr(u.Path); err != nil {
			return err
		}
	}
	b, err := io.ReadAll(io.LimitReader(u.Body, u.Size+1))
	if err != nil {
		return err
	}
	sum := sha256.Sum256(b)
	if int64(len(b)) != u.Size || hex.EncodeToString(sum[:]) != u.SHA256 {
		return deploykit.Errorf(deploykit.EINVALID, "The file doesn't match its size and SHA-256.")
	}
	mode := u.Mode
	if mode == 0 {
		mode = 0o644
	}
	tmp := u.Path + ".tmp"
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return err
	}
	return os.Rename(tmp, u.Path)
}

type fakeJobs struct {
	mu      sync.Mutex
	jobs    map[deploykit.JobID]*fakeJob
	changed chan struct{}
	starts  int
}

type fakeJob struct {
	argv   []string
	output bytes.Buffer
	status deploykit.JobStatus
}

func newFakeJobs() *fakeJobs {
	return &fakeJobs{jobs: map[deploykit.JobID]*fakeJob{}, changed: make(chan struct{})}
}

func (f *fakeJobs) StartJob(_ context.Context, id deploykit.JobID, argv []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.jobs[id]; ok {
		return nil
	}
	f.starts++
	f.jobs[id] = &fakeJob{argv: argv, status: deploykit.JobStatus{State: deploykit.JobRunning, StartedAt: time.Now()}}
	f.signal()
	return nil
}

func (f *fakeJobs) signal() {
	close(f.changed)
	f.changed = make(chan struct{})
}

func (f *fakeJobs) write(id deploykit.JobID, s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.jobs[id].output.WriteString(s)
	f.signal()
}

func (f *fakeJobs) omit(id deploykit.JobID, n int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.jobs[id].status.OutputOmitted = n
}

func (f *fakeJobs) finish(id deploykit.JobID, code int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j := f.jobs[id]
	j.status.State = deploykit.JobSucceeded
	if code != 0 {
		j.status.State = deploykit.JobFailed
	}
	j.status.ExitCode, j.status.EndedAt = &code, time.Now()
	f.signal()
}

func (f *fakeJobs) has(id deploykit.JobID) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.jobs[id]
	return ok
}

func (f *fakeJobs) startCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.starts
}

func (f *fakeJobs) AttachJob(ctx context.Context, id deploykit.JobID, offset int64, follow bool, w io.Writer) (*deploykit.JobStatus, error) {
	for {
		f.mu.Lock()
		j, ok := f.jobs[id]
		if !ok {
			f.mu.Unlock()
			return nil, deploykit.Errorf(deploykit.ENOTFOUND, "The server has no record of the job.")
		}
		out, st, ch := bytes.Clone(j.output.Bytes()), j.status, f.changed
		f.mu.Unlock()
		if offset < int64(len(out)) {
			n, err := w.Write(out[offset:])
			offset += int64(n)
			if err != nil {
				return nil, err
			}
		}
		st.Offset = offset
		if !follow || st.State.Done() {
			return &st, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ch:
		}
	}
}

func (f *fakeJobs) CancelJob(_ context.Context, id deploykit.JobID) (*deploykit.JobStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j, ok := f.jobs[id]
	if !ok {
		return nil, deploykit.Errorf(deploykit.ENOTFOUND, "The server has no record of the job.")
	}
	if !j.status.State.Done() {
		j.status.State, j.status.EndedAt = deploykit.JobCancelled, time.Now()
	}
	f.signal()
	st := j.status
	return &st, nil
}

func (f *fakeJobs) FindJobs(context.Context) ([]deploykit.JobID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Collect(maps.Keys(f.jobs)), nil
}

func (f *fakeJobs) DeleteJob(_ context.Context, id deploykit.JobID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if j, ok := f.jobs[id]; ok && !j.status.State.Done() {
		return deploykit.Errorf(deploykit.ECONFLICT, "The job is still running.")
	}
	delete(f.jobs, id)
	return nil
}

type fakeUpdater struct {
	mu        sync.Mutex
	versions  []string
	builds    [][]byte
	confirmed int
	err       error
}

func (u *fakeUpdater) Upgrade(_ context.Context, version string, build *deploykit.AgentBuild, _ time.Duration) error {
	b, err := io.ReadAll(io.LimitReader(build.Body, build.Size))
	if err != nil {
		return err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.err != nil {
		return u.err
	}
	u.versions = append(u.versions, version)
	u.builds = append(u.builds, b)
	return nil
}

func (u *fakeUpdater) Confirm() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.confirmed++
	return nil
}

func (u *fakeUpdater) confirmations() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.confirmed
}

type fakeMetrics struct {
	mu      sync.Mutex
	live    []*deploykit.ServerMetrics
	minutes []*deploykit.ServerMetrics
	reads   int
}

func (m *fakeMetrics) record(minutes ...time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, at := range minutes {
		m.minutes = append(m.minutes, fullMetrics(at))
	}
}

func fullMetrics(at time.Time) *deploykit.ServerMetrics {
	const most = 1 << 60
	return &deploykit.ServerMetrics{
		Time: at, Samples: 30, Cores: 128, CPU: 0.1234, CPUPeak: 0.9876,
		MemoryUsed: most + 1, MemoryPeak: most + 2, MemoryTotal: most + 3,
		DiskUsed: most + 4, DiskTotal: most + 5,
		NetworkInPerSecond: most + 6, NetworkInPerSecondPeak: most + 7, NetworkOutPerSecond: most + 8, NetworkOutPerSecondPeak: most + 9,
	}
}

func (m *fakeMetrics) LiveMetrics(after time.Time) []*deploykit.ServerMetrics {
	m.mu.Lock()
	defer m.mu.Unlock()
	last := slices.IndexFunc(m.live, func(s *deploykit.ServerMetrics) bool { return s.Time.Equal(after) })
	return slices.Clone(m.live[last+1:])
}

func (m *fakeMetrics) FinishedMetricMinutes(after, until time.Time, limit int) []*deploykit.ServerMetrics {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reads++
	var found []*deploykit.ServerMetrics
	for _, minute := range m.minutes {
		if minute.Time.After(after) && !minute.Time.After(until) && len(found) < limit {
			found = append(found, minute)
		}
	}
	return found
}

func (m *fakeMetrics) readCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.reads
}

type fakeApps struct {
	states []*deploykit.AppState
	lines  []*deploykit.LogLine

	mu       sync.Mutex
	applied  []*deploykit.ServerSpec
	err      error
	filters  []deploykit.LogFilter
	watching int
}

func (f *fakeApps) Apply(_ context.Context, spec *deploykit.ServerSpec) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err == nil {
		f.applied = append(f.applied, spec)
	}
	return f.err
}

func (f *fakeApps) WatchApps(ctx context.Context, report func([]*deploykit.AppState) error) error {
	f.addWatcher(1)
	defer f.addWatcher(-1)
	if err := report(f.states); err != nil {
		return err
	}
	<-ctx.Done()
	return ctx.Err()
}

func (f *fakeApps) addWatcher(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.watching += n
}

func (f *fakeApps) isWatched() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.watching > 0
}

func (f *fakeApps) ReadLogs(_ context.Context, id deploykit.AppID, filter deploykit.LogFilter, each func(*deploykit.LogLine) error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.filters = append(f.filters, filter)
	for _, line := range f.lines {
		if err := each(line); err != nil {
			return err
		}
	}
	return f.err
}

func (f *fakeApps) FollowLogs(ctx context.Context, id deploykit.AppID, filter deploykit.LogFilter, each func(*deploykit.LogLine) error) error {
	if err := f.ReadLogs(ctx, id, filter, each); err != nil {
		return err
	}
	<-ctx.Done()
	return ctx.Err()
}

type fakeBaseline struct {
	mu      sync.Mutex
	applied []deploykit.Baseline
	err     error
	fixing  bool
	reports []*deploykit.BaselineReport
}

func (f *fakeBaseline) ApplyBaseline(baseline deploykit.Baseline) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err == nil {
		f.applied = append(f.applied, baseline)
	}
	return f.err
}

func (f *fakeBaseline) WatchBaseline(ctx context.Context, report func([]*deploykit.BaselineReport) error) error {
	if err := report(f.reports); err != nil {
		return err
	}
	<-ctx.Done()
	return ctx.Err()
}

func (f *fakeBaseline) IsFixing() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.fixing
}

func (f *fakeBaseline) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

type fakeNetwork struct {
	mu      sync.Mutex
	applied []*deploykit.NetworkSpec
	err     error
	report  *deploykit.NetworkReport
}

func (f *fakeNetwork) ApplyNetwork(spec *deploykit.NetworkSpec) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err == nil {
		f.applied = append(f.applied, spec)
	}
	return f.err
}

func (f *fakeNetwork) WatchNetwork(ctx context.Context, report func(*deploykit.NetworkReport) error) error {
	if err := report(f.report); err != nil {
		return err
	}
	<-ctx.Done()
	return ctx.Err()
}

func (f *fakeNetwork) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}
