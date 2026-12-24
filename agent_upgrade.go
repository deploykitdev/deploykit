package deploykit

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"time"
)

const (
	agentUpgradePoll       = 10 * time.Second
	AgentUpgradeTimeout    = 5 * time.Minute
	agentUpgradeRetryDelay = 15 * time.Minute
)

type AgentUpgrader struct {
	version      string
	agents       AgentService
	serverAgents ServerAgentService
	servers      ServerService
	jobs         JobService

	Logger *slog.Logger

	pending *pendingAgentUpgrade
	retryAt map[ServerID]time.Time

	cancel context.CancelFunc
	done   chan struct{}
}

type pendingAgentUpgrade struct {
	server     ServerID
	since      time.Time
	answerLost bool
}

func NewAgentUpgrader(version string, agents AgentService, serverAgents ServerAgentService, servers ServerService, jobs JobService) *AgentUpgrader {
	return &AgentUpgrader{
		version:      version,
		agents:       agents,
		serverAgents: serverAgents,
		servers:      servers,
		jobs:         jobs,
		Logger:       slog.New(slog.DiscardHandler),
		retryAt:      map[ServerID]time.Time{},
	}
}

func (u *AgentUpgrader) Open() error {
	if u.cancel != nil {
		return errors.New("already opened")
	}
	ctx, cancel := context.WithCancel(context.Background())
	u.cancel, u.done = cancel, make(chan struct{})
	go func() {
		defer close(u.done)
		for {
			if err := u.step(ctx); err != nil && ctx.Err() == nil {
				u.Logger.Error("upgrade agents", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(agentUpgradePoll):
			}
		}
	}()
	return nil
}

func (u *AgentUpgrader) Close() error {
	if u.cancel == nil {
		return nil
	}
	u.cancel()
	<-u.done
	return nil
}

func (u *AgentUpgrader) step(ctx context.Context) error {
	servers, err := u.serverAgents.FindAgentServers(ctx, time.Now())
	if err != nil {
		return err
	}
	if u.pending != nil {
		return u.settle(ctx, servers)
	}
	candidates := u.candidates(servers)
	if len(candidates) == 0 {
		return nil
	}
	jobs, err := u.jobs.FindRunningJobs(ctx)
	if err != nil {
		return err
	}
	for _, s := range candidates {
		if !slices.ContainsFunc(jobs, func(j *Job) bool { return j.ServerID == s.ID }) {
			return u.upgrade(ctx, s)
		}
	}
	return nil
}

func (u *AgentUpgrader) candidates(servers []*Server) []*Server {
	stopped := map[OrganizationID]bool{}
	for _, s := range servers {
		if s.FailedAgentVersion == u.version && AgentOutdated(s.AgentVersion, u.version) {
			stopped[s.OrganizationID] = true
		}
	}
	var candidates []*Server
	for _, s := range servers {
		if s.Status == ServerReady && !s.ConnectedAt.IsZero() && AgentOutdated(s.AgentVersion, u.version) &&
			!stopped[s.OrganizationID] && !time.Now().Before(u.retryAt[s.ID]) {
			candidates = append(candidates, s)
		}
	}
	return candidates
}

func (u *AgentUpgrader) upgrade(ctx context.Context, s *Server) error {
	sending, cancel := context.WithTimeout(ctx, AgentUpgradeTimeout)
	defer cancel()
	err := u.agents.Upgrade(sending, s.OrganizationID, s.ID)
	if ctx.Err() != nil {
		return nil
	}
	switch code := ErrorCode(err); {
	case err == nil:
		u.pending = &pendingAgentUpgrade{server: s.ID, since: time.Now()}
	case code == EINVALID:
		return u.fail(ctx, s, err)
	case code == EINTERNAL:
		u.Logger.Warn("an agent's upgrade has no known outcome", "server", s.ID, "to", u.version, "err", err)
		u.pending = &pendingAgentUpgrade{server: s.ID, since: time.Now(), answerLost: true}
	default:
		u.retryLater(s, err)
	}
	return nil
}

func (u *AgentUpgrader) settle(ctx context.Context, servers []*Server) error {
	i := slices.IndexFunc(servers, func(s *Server) bool { return s.ID == u.pending.server })
	if i < 0 {
		u.pending = nil
		return nil
	}
	s := servers[i]
	connected := !s.ConnectedAt.IsZero()
	timedOut := time.Since(u.pending.since) >= AgentUpgradeTimeout
	switch {
	case s.AgentVersion == u.version:
		u.Logger.Info("agent upgraded", "server", s.ID, "to", u.version)
		u.pending = nil
	case u.pending.answerLost && (connected || timedOut):
		u.retryLater(s, errors.New("it isn't on the new version"))
	case connected && s.ConnectedAt.After(u.pending.since):
		return u.fail(ctx, s, errors.New("it came back on its old version"))
	case timedOut:
		return u.fail(ctx, s, errors.New("it didn't come back"))
	}
	return nil
}

func (u *AgentUpgrader) retryLater(s *Server, reason error) {
	u.pending = nil
	u.retryAt[s.ID] = time.Now().Add(agentUpgradeRetryDelay)
	u.Logger.Warn("agent not upgraded", "server", s.ID, "to", u.version, "retry", u.retryAt[s.ID], "err", reason)
}

func (u *AgentUpgrader) fail(ctx context.Context, s *Server, reason error) error {
	if _, err := u.servers.UpdateServer(ctx, s.OrganizationID, s.ID, ServerUpdate{FailedAgentVersion: &u.version}); err != nil {
		return err
	}
	u.pending = nil
	u.Logger.Error("stopped upgrading an organization's agents: one failed", "organization", s.OrganizationID, "server", s.ID, "from", s.AgentVersion, "to", u.version, "err", reason)
	return nil
}

var releaseVersion = regexp.MustCompile(`^v?(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$`)

func AgentOutdated(agent, release string) bool {
	return slices.Compare(parseRelease(agent), parseRelease(release)) < 0
}

func parseRelease(version string) []int {
	m := releaseVersion.FindStringSubmatch(version)
	if m == nil {
		return nil
	}
	numbers := make([]int, 3)
	for i := range numbers {
		numbers[i], _ = strconv.Atoi(m[i+1])
	}
	return numbers
}
