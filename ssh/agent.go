package ssh

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.AgentService = (*AgentService)(nil)

type AgentService struct {
	keys    []keyPair
	servers deploykit.ServerService
	agents  deploykit.ServerAgentService
	jobs    deploykit.JobService
	metrics deploykit.MetricService

	Version string
	Builds  map[string]*io.SectionReader

	URL        string
	ReleaseURL string

	Keepalive time.Duration

	DialAfter time.Duration

	HandshakeTimeout time.Duration

	JoinTTL time.Duration

	UpgradeConfirm time.Duration

	// SSHFailureLimit is how many failed logins to a server's sshd the
	// ssh carrier makes per SSHFailureWindow, spaced out, under
	// fail2ban's default of 5 per 10 minutes, so deploykit's address is
	// never banned.
	SSHFailureLimit  int
	SSHFailureWindow time.Duration

	MaxJobOutput      int64
	JobOutputInterval time.Duration

	MetricInterval time.Duration

	Client func(*http.Request) string

	OnSession func(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID)

	Logger *slog.Logger

	Now func() time.Time

	jobServerCheck       time.Duration
	carrierWriteInterval time.Duration
	addressChangePoll    time.Duration
	dialTCP              func(context.Context, netip.AddrPort) (net.Conn, error)

	storingMetrics chan struct{}

	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	serving sync.WaitGroup

	mu          sync.Mutex
	sessions    map[deploykit.ServerID]*session
	downSince   map[deploykit.ServerID]time.Time
	dialing     map[deploykit.ServerID]bool
	following   map[deploykit.JobID]*follower
	sshFailures map[deploykit.ServerID][]time.Time
	handshaking map[string]int
	inbound     int
	upgrading   map[deploykit.ServerID]bool
	changed     map[deploykit.ServerID]chan struct{}

	// attachMu orders attaching a session, after a check of the row's
	// agent key, with changes of that key and with detaching: x/crypto
	// checks a key once, on the unsigned query, so a key ReissueJoin
	// forgets meanwhile must be caught here.
	attachMu sync.Mutex
}

type keyPair struct {
	id      string
	session ssh.Signer
	tunnel  ssh.Signer
	root    ssh.Signer
	join    []byte
}

func newKeyPair(k deploykit.Key) keyPair {
	return keyPair{
		id:      k.ID(),
		session: newSigner(k, "agent session"),
		tunnel:  newSigner(k, "server ssh"),
		root:    newSigner(k, "server root ssh"),
		join:    k.Derive("agent join"),
	}
}

func newSigner(k deploykit.Key, purpose string) ssh.Signer {
	signer, err := ssh.NewSignerFromKey(ed25519.NewKeyFromSeed(k.Derive(purpose)))
	if err != nil {
		panic(err)
	}
	return signer
}

func (kp keyPair) pinFor(srv *deploykit.Server) pin {
	p := pin{ID: kp.id, Session: authorizedKey(kp.session.PublicKey()), Tunnel: authorizedKey(kp.tunnel.PublicKey())}
	if !srv.ConnectionID.IsZero() {
		p.Root = authorizedKey(kp.root.PublicKey())
	}
	return p
}

func NewAgentService(keys deploykit.Keyring, servers deploykit.ServerService, agents deploykit.ServerAgentService, jobs deploykit.JobService, metrics deploykit.MetricService) *AgentService {
	s := &AgentService{
		servers:           servers,
		agents:            agents,
		jobs:              jobs,
		metrics:           metrics,
		Version:           "dev",
		Keepalive:         10 * time.Second,
		DialAfter:         30 * time.Second,
		HandshakeTimeout:  10 * time.Second,
		JoinTTL:           time.Hour,
		SSHFailureLimit:   3,
		SSHFailureWindow:  10 * time.Minute,
		MaxJobOutput:      deploykit.MaxJobOutput,
		JobOutputInterval: 2 * time.Second,
		MetricInterval:    3 * time.Minute,
		Client:            func(r *http.Request) string { return client(r.RemoteAddr) },
		OnSession:         func(context.Context, deploykit.OrganizationID, deploykit.ServerID) {},
		Logger:            slog.New(slog.DiscardHandler),
		Now:               time.Now,

		jobServerCheck:       30 * time.Second,
		carrierWriteInterval: 10 * time.Second,
		addressChangePoll:    5 * time.Second,
		dialTCP:              dialTCP,

		storingMetrics: make(chan struct{}, 1),

		sessions:    map[deploykit.ServerID]*session{},
		downSince:   map[deploykit.ServerID]time.Time{},
		dialing:     map[deploykit.ServerID]bool{},
		following:   map[deploykit.JobID]*follower{},
		sshFailures: map[deploykit.ServerID][]time.Time{},
		handshaking: map[string]int{},
		upgrading:   map[deploykit.ServerID]bool{},
		changed:     map[deploykit.ServerID]chan struct{}{},
	}
	for _, k := range append([]deploykit.Key{keys.Current}, keys.Previous...) {
		s.keys = append(s.keys, newKeyPair(k))
	}
	return s
}

func (s *AgentService) Open() error {
	if s.cancel != nil {
		return errors.New("ssh: already opened")
	}
	ctx, cancel := context.WithCancel(context.Background())
	servers, err := s.agents.FindAgentServers(ctx, s.Now())
	if err != nil {
		cancel()
		return fmt.Errorf("find agent servers: %w", err)
	}
	if err := s.checkPins(servers); err != nil {
		cancel()
		return err
	}
	jobs, err := s.jobs.FindRunningJobs(ctx)
	if err != nil {
		cancel()
		return fmt.Errorf("find running jobs: %w", err)
	}
	s.mu.Lock()
	s.ctx, s.cancel = ctx, cancel
	now := s.Now()
	for _, srv := range servers {
		s.downSince[srv.ID] = now
	}
	s.mu.Unlock()
	for _, srv := range servers {
		if !srv.ConnectedAt.IsZero() {
			s.recordDisconnected(srv.OrganizationID, srv.ID)
		}
		if worthDialing(srv) {
			s.startDialing(srv.ID)
		}
	}
	for _, job := range jobs {
		s.follow(job)
	}
	s.wg.Go(s.scan)
	return nil
}

func (s *AgentService) Close() error {
	if s.cancel == nil {
		return nil
	}
	s.mu.Lock()
	s.cancel()
	s.mu.Unlock()
	s.serving.Wait()
	s.wg.Wait()
	return nil
}

func (s *AgentService) checkPins(servers []*deploykit.Server) error {
	var stranded []string
	for _, srv := range servers {
		if len(srv.AgentPins) == 0 {
			continue
		}
		if _, ok := s.findKeyPair(srv.AgentPins[0]); !ok {
			stranded = append(stranded, fmt.Sprintf("%s (%s, key %s)", srv.Name, srv.ID, srv.AgentPins[0]))
			continue
		}
		for _, id := range srv.AgentPins[1:] {
			if _, ok := s.findKeyPair(id); !ok {
				s.Logger.Warn("an agent trusts a dropped key until its next session", "server", srv.ID, "key", id)
			}
		}
	}
	if len(stranded) > 0 {
		return deploykit.Errorf(deploykit.ECONFLICT, "These servers' agents trust an app key that isn't given: {servers}. Give it as a previous key until they have connected.",
			deploykit.Params{"servers": deploykit.Verbatim(strings.Join(stranded, ", "))})
	}
	return nil
}

const serverScan = 30 * time.Second

func (s *AgentService) scan() {
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-time.After(serverScan):
		}
		servers, err := s.agents.FindAgentServers(s.ctx, s.Now())
		if err != nil {
			s.Logger.Error("find agent servers", "err", err)
			continue
		}
		for _, srv := range servers {
			if worthDialing(srv) {
				s.startDialing(srv.ID)
			}
		}
	}
}

func (s *AgentService) keyPair(id string) keyPair {
	if kp, ok := s.findKeyPair(id); ok {
		return kp
	}
	return s.keys[0]
}

func (s *AgentService) findKeyPair(id string) (keyPair, bool) {
	for _, kp := range s.keys {
		if kp.id == id {
			return kp, true
		}
	}
	return keyPair{}, false
}

func (s *AgentService) pins(srv *deploykit.Server) []pin {
	pins := make([]pin, len(s.keys))
	for i, kp := range s.keys {
		pins[i] = kp.pinFor(srv)
	}
	return pins
}

func (s *AgentService) signalLocked(id deploykit.ServerID) {
	if ch := s.changed[id]; ch != nil {
		close(ch)
		delete(s.changed, id)
	}
}

func (s *AgentService) changedLocked(id deploykit.ServerID) <-chan struct{} {
	if s.changed[id] == nil {
		s.changed[id] = make(chan struct{})
	}
	return s.changed[id]
}

func (s *AgentService) current(id deploykit.ServerID) *session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[id]
}

func (s *AgentService) waitSession(ctx context.Context, id deploykit.ServerID) (*session, error) {
	for {
		s.mu.Lock()
		sess, ch := s.sessions[id], s.changedLocked(id)
		s.mu.Unlock()
		if sess != nil {
			return sess, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ch:
		}
	}
}

func (s *AgentService) session(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*session, error) {
	if _, err := s.servers.FindServerByID(ctx, orgID, id); err != nil {
		return nil, err
	}
	sess := s.current(id)
	if sess == nil || sess.orgID != orgID {
		return nil, errNotConnected
	}
	return sess, nil
}

var errNotConnected = deploykit.Errorf(deploykit.ECONFLICT, "The server's agent isn't connected.")

type sessionStatus struct {
	Connected bool
	Via       deploykit.Carrier
	Version   string
	Since     time.Time
}

func (s *AgentService) status(orgID deploykit.OrganizationID, id deploykit.ServerID) sessionStatus {
	sess := s.current(id)
	if sess == nil || orgID.IsZero() || sess.orgID != orgID {
		return sessionStatus{}
	}
	return sessionStatus{Connected: true, Via: sess.via, Version: sess.version, Since: sess.since}
}

func (s *AgentService) Disconnect(orgID deploykit.OrganizationID, id deploykit.ServerID) {
	s.attachMu.Lock()
	defer s.attachMu.Unlock()
	if sess := s.current(id); sess != nil && !orgID.IsZero() && sess.orgID == orgID {
		sess.conn.Close()
	}
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
