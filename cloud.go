package deploykit

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

// CloudService is what deploykit does at providers for an organization:
// the writes that must ask a provider first. The transport checks the role
// rules (CanChangeConnections, CanChangeServers) before calling.
type CloudService interface {
	Providers() []ProviderInfo

	// Connect checks creds with conn's provider and creates the
	// connection in orgID. Returns EINVALID if the provider isn't in the
	// catalog, creds don't have its fields, or the provider refuses them.
	Connect(ctx context.Context, orgID OrganizationID, conn *Connection, creds Credentials) error

	// UpdateConnection updates a connection of orgID. New credentials are
	// checked with the provider first, and must still reach every server
	// made with the connection, or it returns EINVALID. Returns ENOTFOUND
	// if orgID has no connection with id.
	UpdateConnection(ctx context.Context, orgID OrganizationID, id ConnectionID, upd ConnectionUpdate) (*Connection, error)

	// ServerOptions returns where and in what sizes a connection of orgID
	// can make servers. Returns ENOTFOUND if orgID has no connection with
	// id, and EINVALID if it can't make servers.
	ServerOptions(ctx context.Context, orgID OrganizationID, id ConnectionID) (*ServerOptions, error)

	CreateServer(ctx context.Context, orgID OrganizationID, server *Server) error

	ChangeServer(ctx context.Context, orgID OrganizationID, id ServerID, change ServerChange) (*Server, error)

	DeleteServer(ctx context.Context, orgID OrganizationID, id ServerID) (*Server, error)

	// ForgetServer removes a failed server of orgID from deploykit
	// without asking its provider, for one the provider has lost or the
	// connection can no longer reach. If it still exists at the provider,
	// it is billed there and nothing here can delete it. Returns
	// ENOTFOUND if orgID has no server with id, and ECONFLICT if it
	// hasn't failed.
	ForgetServer(ctx context.Context, orgID OrganizationID, id ServerID) error
}

var _ CloudService = (*Clouds)(nil)

// Clouds is the CloudService, and the worker that makes and deletes
// servers at their providers.
//
// It is per process: two processes on one database would both work on
// the same servers.
type Clouds struct {
	providers   *Providers
	connections ConnectionService
	servers     ServerService
	agents      AgentService
	sender      *ServerSender

	// PollInterval is how often the worker looks for servers to move on,
	// besides when a change asks it to. Defaults to 5 seconds.
	PollInterval time.Duration

	// StartTimeout is how long a server may take from being recorded to
	// running before it is marked failed. Defaults to 15 minutes.
	StartTimeout time.Duration

	// MaxRetryDelay caps how long the worker waits before trying a
	// server again, as it doubles the wait from 5 seconds or follows a
	// provider's RetryAfter. Defaults to 5 minutes.
	MaxRetryDelay time.Duration

	// MaxSteps is how many servers the worker moves on at once, so a burst
	// of servers doesn't hit a provider's rate limit at once. Defaults to
	// 10.
	MaxSteps int

	// Logger receives the errors the worker will retry. Defaults to
	// discarding them.
	Logger *slog.Logger

	// Defaults to time.Now; tests replace it.
	Now func() time.Time

	wake   chan struct{}
	cancel context.CancelFunc
	done   chan struct{}
	steps  sync.WaitGroup

	mu   sync.Mutex
	busy map[ServerID]bool
}

func NewClouds(providers *Providers, connections ConnectionService, servers ServerService, agents AgentService, sender *ServerSender) *Clouds {
	return &Clouds{
		providers:     providers,
		connections:   connections,
		servers:       servers,
		agents:        agents,
		sender:        sender,
		PollInterval:  5 * time.Second,
		StartTimeout:  15 * time.Minute,
		MaxRetryDelay: 5 * time.Minute,
		MaxSteps:      10,
		Logger:        slog.New(slog.DiscardHandler),
		Now:           time.Now,
		wake:          make(chan struct{}, 1),
		busy:          map[ServerID]bool{},
	}
}

func (c *Clouds) Providers() []ProviderInfo {
	return c.providers.Infos()
}

func (c *Clouds) Connect(ctx context.Context, orgID OrganizationID, conn *Connection, creds Credentials) error {
	conn.Name = strings.TrimSpace(conn.Name)
	var v Invalid
	v.Merge(conn.Validate())
	var p Provider
	if conn.Provider != "" {
		var err error
		p, err = c.providers.Find(conn.Provider)
		v.Merge(err)
	}
	if p != nil {
		v.Merge(ValidateCredentials(p.Info(), creds))
	}
	if err := v.Err(); err != nil {
		return err
	}
	if err := p.Connect(creds).Verify(ctx); err != nil {
		return err
	}
	return c.connections.CreateConnection(ctx, orgID, conn, creds)
}

func (c *Clouds) UpdateConnection(ctx context.Context, orgID OrganizationID, id ConnectionID, upd ConnectionUpdate) (*Connection, error) {
	if upd.Credentials == nil {
		return c.connections.UpdateConnection(ctx, orgID, id, upd)
	}
	conn, err := c.connections.FindConnectionByID(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	p, err := c.provider(conn)
	if err != nil {
		return conn, err
	}
	if err := ValidateCredentials(p.Info(), upd.Credentials); err != nil {
		return conn, err
	}
	cloud := p.Connect(upd.Credentials)
	if err := cloud.Verify(ctx); err != nil {
		return conn, err
	}
	if err := c.checkReach(ctx, cloud, conn); err != nil {
		return conn, err
	}
	return c.connections.UpdateConnection(ctx, orgID, id, upd)
}

// checkReach returns EINVALID if cloud can't find a server made with
// conn, as when new credentials are for another account. Failed and
// deleting servers are checked too: one may still be billed, and the new
// credentials would then delete it as though it were gone. A server made
// meanwhile isn't checked.
func (c *Clouds) checkReach(ctx context.Context, cloud Cloud, conn *Connection) error {
	sc, ok := cloud.(ServerCloud)
	if !ok {
		return nil
	}
	servers, _, err := c.servers.FindServers(ctx, conn.OrganizationID, ServerFilter{ConnectionID: &conn.ID})
	if err != nil {
		return err
	}
	for _, s := range servers {
		if s.CloudID == "" {
			continue
		}
		_, err := sc.FindServer(ctx, s.ID)
		if ErrorCode(err) == ENOTFOUND {
			return Errorf(EINVALID, "These credentials don't reach the server {name}, made with the ones they replace.", Params{"name": Verbatim(s.Name)})
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (c *Clouds) ServerOptions(ctx context.Context, orgID OrganizationID, id ConnectionID) (*ServerOptions, error) {
	sc, err := c.serverCloud(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	return sc.ServerOptions(ctx)
}

func (c *Clouds) CreateServer(ctx context.Context, orgID OrganizationID, server *Server) error {
	server.Name = strings.TrimSpace(server.Name)
	server.CloudID, server.Problem = "", nil
	server.Attempts, server.NextAttemptAt = 0, time.Time{}
	if server.ConnectionID.IsZero() {
		return c.createBrought(ctx, orgID, server)
	}
	server.Status = ServerCreating
	server.IPv4, server.IPv6 = netip.Addr{}, netip.Addr{}
	server.SSHPort, server.ListenPort = 22, 0
	if err := server.Validate(); err != nil {
		return err
	}
	sc, err := c.serverCloud(ctx, orgID, server.ConnectionID)
	if err != nil {
		return err
	}
	opts, err := sc.ServerOptions(ctx)
	if err != nil {
		return err
	}
	sr, ok := opts.Size(server.Size, server.Region)
	if !ok {
		var v Invalid
		if !slices.ContainsFunc(opts.Regions, func(r Region) bool { return r.ID == server.Region }) {
			v.Add("region", FieldInvalid, "Choose a region from the list.")
		} else {
			v.Add("size", FieldInvalid, "Choose a size offered in this region.")
		}
		return v.Err()
	}
	if sr.SoldOut {
		var v Invalid
		v.Add("size", FieldInvalid, "This size is out of stock in this region right now. Choose another.")
		return v.Err()
	}
	if err := c.agents.CreateServer(ctx, orgID, server); err != nil {
		return err
	}
	c.wakeUp()
	return nil
}

func (c *Clouds) createBrought(ctx context.Context, orgID OrganizationID, server *Server) error {
	server.Status = ServerRunning
	server.Region, server.Size = "", ""
	if err := server.Validate(); err != nil {
		return err
	}
	return c.agents.CreateServer(ctx, orgID, server)
}

func (c *Clouds) ChangeServer(ctx context.Context, orgID OrganizationID, id ServerID, change ServerChange) (*Server, error) {
	server, err := c.servers.UpdateServer(ctx, orgID, id, ServerUpdate{SecurityUpdates: change.SecurityUpdates})
	if err != nil {
		return nil, err
	}
	c.sender.Wake(id)
	return server, nil
}

func (c *Clouds) DeleteServer(ctx context.Context, orgID OrganizationID, id ServerID) (*Server, error) {
	server, err := c.servers.UpdateServer(ctx, orgID, id, ServerUpdate{Status: new(ServerDeleting)})
	if err != nil {
		return server, err
	}
	c.wakeUp()
	return server, nil
}

func (c *Clouds) ForgetServer(ctx context.Context, orgID OrganizationID, id ServerID) error {
	server, err := c.servers.FindServerByID(ctx, orgID, id)
	if err != nil {
		return err
	}
	if server.Status != ServerFailed {
		return Errorf(ECONFLICT, "Only a failed server can be removed from deploykit.")
	}
	if err := c.servers.DeleteServer(ctx, orgID, id, ServerFailed); err != nil {
		return err
	}
	c.agents.Disconnect(orgID, id)
	c.sender.WakeOthers(orgID, id)
	return nil
}

var errNoServers = Errorf(EINVALID, "This connection can't make servers.")

func (c *Clouds) provider(conn *Connection) (Provider, error) {
	p, err := c.providers.Find(conn.Provider)
	if err != nil {
		return nil, Errorf(EINVALID, "This install can't connect to {provider}.", Params{"provider": Verbatim(conn.Provider)})
	}
	return p, nil
}

func (c *Clouds) serverCloud(ctx context.Context, orgID OrganizationID, id ConnectionID) (ServerCloud, error) {
	conn, err := c.connections.FindConnectionByID(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	p, err := c.provider(conn)
	if err != nil {
		return nil, err
	}
	if !p.Info().Can(CapabilityServers) {
		return nil, errNoServers
	}
	creds, err := c.connections.FindConnectionCredentials(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	sc, ok := p.Connect(creds).(ServerCloud)
	if !ok {
		return nil, errNoServers
	}
	return sc, nil
}

func (c *Clouds) Open() error {
	if c.cancel != nil {
		return errors.New("clouds: already opened")
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel, c.done = cancel, make(chan struct{})
	go func() {
		defer close(c.done)
		c.run(ctx)
	}()
	return nil
}

// Close stops the worker and waits for the steps it began, which are
// cancelled, and resumed by the worker of the next process.
func (c *Clouds) Close() error {
	if c.cancel == nil {
		return nil
	}
	c.cancel()
	<-c.done
	c.steps.Wait()
	return nil
}

func (c *Clouds) wakeUp() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *Clouds) run(ctx context.Context) {
	t := time.NewTicker(c.PollInterval)
	defer t.Stop()
	for {
		c.tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-c.wake:
		}
	}
}

// tick starts a step for each server in progress that has none running,
// each in its own goroutine, since a provider may take minutes to answer.
func (c *Clouds) tick(ctx context.Context) {
	servers, err := c.servers.FindServersInProgress(ctx)
	if err != nil {
		if ctx.Err() == nil {
			c.Logger.ErrorContext(ctx, "find servers in progress", "err", err)
		}
		return
	}
	now := c.Now()
	for _, s := range servers {
		if s.NextAttemptAt.After(now) || !c.claim(s.ID) {
			continue
		}
		c.steps.Add(1)
		go func() {
			defer c.steps.Done()
			defer c.release(s.ID)
			if err := c.step(ctx, s); err != nil && ctx.Err() == nil {
				c.Logger.ErrorContext(ctx, "move server on", "server", s.ID, "status", s.Status, "err", err)
			}
		}()
	}
}

func (c *Clouds) claim(id ServerID) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.busy[id] || len(c.busy) >= c.MaxSteps {
		return false
	}
	c.busy[id] = true
	return true
}

func (c *Clouds) release(id ServerID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.busy, id)
}

// step moves s on by one status, if it can. An error it returns is
// retried at the next tick.
func (c *Clouds) step(ctx context.Context, s *Server) error {
	if s.ConnectionID.IsZero() {
		if s.Status != ServerDeleting {
			return nil
		}
		return c.forget(ctx, s)
	}
	sc, err := c.serverCloud(ctx, s.OrganizationID, s.ConnectionID)
	if err != nil {
		return c.failOrRetry(ctx, s, err)
	}
	switch s.Status {
	case ServerCreating:
		cs, err := sc.FindServer(ctx, s.ID)
		if ErrorCode(err) == ENOTFOUND {
			cs, err = c.createAtProvider(ctx, sc, s)
		}
		// A provider slow to list what it just made refuses to make it
		// again; the server is then ours, and found on a second look.
		if ErrorCode(err) == ECONFLICT {
			if found, ferr := sc.FindServer(ctx, s.ID); ferr == nil {
				cs, err = found, nil
			}
		}
		if err != nil {
			return c.failOrRetry(ctx, s, err)
		}
		return c.advance(ctx, s, cs)

	case ServerStarting:
		cs, err := sc.FindServer(ctx, s.ID)
		if ErrorCode(err) == ENOTFOUND {
			return c.fail(ctx, s, Errorf(ENOTFOUND, "The server was deleted at the provider."))
		}
		if err != nil {
			return c.failOrRetry(ctx, s, err)
		}
		if !cs.Running {
			if c.timedOut(s) {
				return c.fail(ctx, s, errStartTimeout)
			}
			return nil
		}
		return c.advance(ctx, s, cs)

	case ServerDeleting:
		if err := sc.DeleteServer(ctx, s.ID); err != nil && ErrorCode(err) != ENOTFOUND {
			return c.failOrRetry(ctx, s, err)
		}
		return c.forget(ctx, s)
	}
	return nil
}

func (c *Clouds) createAtProvider(ctx context.Context, sc ServerCloud, s *Server) (*CloudServer, error) {
	req := ServerRequest{ID: s.ID, Name: s.Name, Region: s.Region, Size: s.Size}
	if s.JoinNonce != nil {
		in, err := c.agents.Install(s, "")
		if err != nil {
			return nil, err
		}
		req.UserData, req.RootKey = in.CloudInit, in.RootKey
	}
	return sc.CreateServer(ctx, req)
}

func (c *Clouds) forget(ctx context.Context, s *Server) error {
	if err := c.servers.DeleteServer(ctx, s.OrganizationID, s.ID, ServerDeleting); err != nil {
		return err
	}
	c.agents.Disconnect(s.OrganizationID, s.ID)
	c.sender.WakeOthers(s.OrganizationID, s.ID)
	return nil
}

var errStartTimeout = Errorf(EINTERNAL, "The server didn't start in time.")

func (c *Clouds) timedOut(s *Server) bool {
	return c.Now().Sub(s.CreatedAt) > c.StartTimeout
}

func (c *Clouds) advance(ctx context.Context, s *Server, cs *CloudServer) error {
	status := ServerStarting
	if cs.Running {
		status = ServerRunning
		if !s.ConnectedAt.IsZero() {
			status = ServerReady
		}
	}
	updated, err := c.servers.UpdateServer(ctx, s.OrganizationID, s.ID, ServerUpdate{
		IfStatus: &s.Status,
		Status:   &status,
		CloudID:  &cs.CloudID,
		IPv4:     &cs.IPv4,
		IPv6:     &cs.IPv6,
	})
	if ErrorCode(err) == ECONFLICT {
		return nil
	}
	if err != nil || updated.Status != ServerRunning || updated.ConnectedAt.IsZero() {
		return err
	}
	running, ready := ServerRunning, ServerReady
	_, err = c.servers.UpdateServer(ctx, s.OrganizationID, s.ID, ServerUpdate{IfStatus: &running, Status: &ready})
	if ErrorCode(err) == ECONFLICT {
		return nil
	}
	return err
}

func (c *Clouds) failOrRetry(ctx context.Context, s *Server, err error) error {
	if ctx.Err() != nil {
		return nil
	}
	if refused(err) {
		c.Logger.InfoContext(ctx, "provider refused", "server", s.ID, "status", s.Status, "err", err)
		return c.fail(ctx, s, problem(err))
	}
	if s.Status != ServerDeleting && c.timedOut(s) {
		c.Logger.ErrorContext(ctx, "move server on", "server", s.ID, "status", s.Status, "err", err)
		return c.fail(ctx, s, errStartTimeout)
	}
	return c.retry(ctx, s, err)
}

// retry records a failed attempt and when to make the next one.
func (c *Clouds) retry(ctx context.Context, s *Server, err error) error {
	attempts := s.Attempts + 1
	delay := c.retryDelay(attempts, err)
	next := c.Now().Add(delay)
	c.Logger.WarnContext(ctx, "retry server", "server", s.ID, "status", s.Status, "attempt", attempts, "in", delay, "err", err)
	_, uerr := c.servers.UpdateServer(ctx, s.OrganizationID, s.ID, ServerUpdate{IfStatus: &s.Status, Attempts: &attempts, NextAttemptAt: &next})
	if ErrorCode(uerr) == ECONFLICT {
		return nil
	}
	return uerr
}

// retryDelay is what the provider asked for, or else 5 seconds doubled
// for each attempt after the first, at most MaxRetryDelay.
func (c *Clouds) retryDelay(attempts int, err error) time.Duration {
	if e := (*Error)(nil); errors.As(err, &e) && e.RetryAfter > 0 {
		return min(e.RetryAfter, c.MaxRetryDelay)
	}
	delay := 5 * time.Second
	for range min(attempts-1, 16) {
		delay *= 2
	}
	return min(delay, c.MaxRetryDelay)
}

func refused(err error) bool {
	switch ErrorCode(err) {
	case EINVALID, ECONFLICT, EFORBIDDEN, ENOTFOUND:
		return true
	}
	return false
}

func problem(err error) *Error {
	var e *Error
	if !errors.As(err, &e) {
		return Errorf(EINTERNAL, "Internal error.")
	}
	return &Error{Code: e.Code, Text: e.Text, Params: e.Params}
}

func (c *Clouds) fail(ctx context.Context, s *Server, p *Error) error {
	failed := ServerFailed
	_, err := c.servers.UpdateServer(ctx, s.OrganizationID, s.ID, ServerUpdate{IfStatus: &s.Status, Status: &failed, Problem: p})
	if ErrorCode(err) == ECONFLICT {
		return nil
	}
	return err
}
