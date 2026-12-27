package deploykit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"sync"
	"time"
)

type ServerSender struct {
	agents AgentService
	apps   ServerAppService

	RetryDelay     time.Duration
	ResendInterval time.Duration
	TellOthersWait time.Duration
	RecordWait     time.Duration
	ReplayMemory   time.Duration

	Logger *slog.Logger

	mu       sync.Mutex
	lines    map[ServerID]*serverLine
	problems map[ServerID]*Error
}

type serverLine struct {
	serving chan struct{}
	changed chan struct{}
	orgID   OrganizationID

	nextNetworkReport time.Time

	networkKey   NetworkKey
	seenFrom     netip.AddrPort
	lastSighting time.Time
	lastSentAt   time.Time
	nextSighting time.Time
}

func (l *serverLine) wake() {
	select {
	case l.changed <- struct{}{}:
	default:
	}
}

func (l *serverLine) forgetChanges() {
	select {
	case <-l.changed:
	default:
	}
}

func NewServerSender(agents AgentService, apps ServerAppService) *ServerSender {
	return &ServerSender{
		agents:         agents,
		apps:           apps,
		RetryDelay:     5 * time.Second,
		ResendInterval: 5 * time.Minute,
		TellOthersWait: 5 * time.Second,
		RecordWait:     time.Second,
		ReplayMemory:   time.Minute,
		Logger:         slog.New(slog.DiscardHandler),
		lines:          map[ServerID]*serverLine{},
		problems:       map[ServerID]*Error{},
	}
}

func (s *ServerSender) line(id ServerID) *serverLine {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lines[id] == nil {
		s.lines[id] = &serverLine{serving: make(chan struct{}, 1), changed: make(chan struct{}, 1)}
	}
	return s.lines[id]
}

func (s *ServerSender) Wake(id ServerID) {
	s.line(id).wake()
}

func (s *ServerSender) WakeOthers(orgID OrganizationID, id ServerID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for other, line := range s.lines {
		if other != id && line.orgID == orgID {
			line.wake()
		}
	}
}

func (s *ServerSender) Problem(id ServerID) *Error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.problems[id]
}

func (s *ServerSender) setProblem(id ServerID, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		delete(s.problems, id)
		return
	}
	var refused *Error
	if !errors.As(err, &refused) {
		refused = Errorf(ECONFLICT, "The server couldn't be told what to run. deploykit keeps trying.")
	}
	s.problems[id] = refused
}

func (s *ServerSender) ServeSession(ctx context.Context, orgID OrganizationID, id ServerID) {
	line := s.line(id)
	select {
	case line.serving <- struct{}{}:
	case <-ctx.Done():
		return
	}
	defer func() { <-line.serving }()
	s.mu.Lock()
	line.orgID = orgID
	line.networkKey, line.seenFrom = "", netip.AddrPort{}
	s.mu.Unlock()
	defer s.setProblem(id, nil)
	line.forgetChanges()
	var watch sync.WaitGroup
	defer watch.Wait()

	watch.Go(func() { s.watch(ctx, id, "baseline", s.watchBaseline(orgID, id)) })
	watch.Go(func() { s.watch(ctx, id, "network", s.watchNetwork(orgID, id)) })

	watchingApps := false
	retry := s.newBackoff()
	for ctx.Err() == nil {
		spec, err := s.apps.FindServerSpec(ctx, orgID, id)
		if spec != nil {
			if !watchingApps && len(spec.Apps) > 0 {
				watchingApps = true
				watch.Go(func() { s.watch(ctx, id, "apps", s.watchApps(orgID, id)) })
			}
			err = errors.Join(err, s.agents.Apps(orgID, id).Apply(ctx, spec))
		}
		if ctx.Err() != nil {
			return
		}
		s.setProblem(id, err)
		wait := s.ResendInterval
		if err == nil {
			retry = s.newBackoff()
		} else {
			wait = retry.next()
			s.Logger.Warn("a server not told all it should run", "server", id, "retry", wait, "err", err)
		}
		select {
		case <-ctx.Done():
		case <-line.changed:
			retry = s.newBackoff()
		case <-time.After(wait):
		}
	}
}

type watchFunc func(ctx context.Context, worked func()) error

func (s *ServerSender) watch(ctx context.Context, id ServerID, what string, watch watchFunc) {
	retry := s.newBackoff()
	logged := ""
	for ctx.Err() == nil {
		err := watch(ctx, func() { retry = s.newBackoff() })
		if ctx.Err() != nil {
			return
		}
		wait := retry.next()
		if said := fmt.Sprint(err); said != logged {
			s.Logger.Warn("a server isn't watched", "server", id, "what", what, "retry", wait, "err", err)
			logged = said
		}
		pause(ctx, wait)
	}
}

func (s *ServerSender) watchApps(orgID OrganizationID, id ServerID) watchFunc {
	return func(ctx context.Context, worked func()) error {
		return s.agents.Apps(orgID, id).WatchApps(ctx, func(states []*AppState) error {
			for _, state := range states {
				if err := s.record(ctx, orgID, id, state); err != nil {
					return err
				}
				worked()
			}
			return nil
		})
	}
}

func (s *ServerSender) watchBaseline(orgID OrganizationID, id ServerID) watchFunc {
	return func(ctx context.Context, worked func()) error {
		return s.agents.WatchBaseline(ctx, orgID, id, func(reports []*BaselineReport) error {
			if err := s.apps.RecordBaseline(ctx, orgID, id, understoodReports(reports)); err != nil {
				return err
			}
			worked()
			return nil
		})
	}
}

func (s *ServerSender) watchNetwork(orgID OrganizationID, id ServerID) watchFunc {
	line := s.line(id)
	return func(ctx context.Context, worked func()) error {
		return s.agents.WatchNetwork(ctx, orgID, id, func(report *NetworkReport) error {
			if !report.Understood() {
				return errors.New("the server's network report isn't understood")
			}
			report.cutOutput()
			pause(ctx, time.Until(line.nextNetworkReport))
			if err := ctx.Err(); err != nil {
				return err
			}
			line.nextNetworkReport = time.Now().Add(s.RecordWait)
			othersMustKnow, err := s.apps.RecordNetwork(ctx, orgID, id, report)
			if err != nil {
				return err
			}
			s.mu.Lock()
			line.networkKey = report.Key
			s.mu.Unlock()
			if othersMustKnow {
				line.nextNetworkReport = time.Now().Add(s.TellOthersWait)
				s.WakeOthers(orgID, id)
			}
			worked()
			return nil
		})
	}
}

func (s *ServerSender) RecordSighting(ctx context.Context, saw *Sighting) {
	for id, orgID := range s.newlySeen(saw) {
		othersMustKnow, err := s.apps.RecordSighting(ctx, orgID, id, saw.Key, saw.From)
		if ErrorCode(err) == ENOTFOUND {
			s.mu.Lock()
			s.lines[id].networkKey = ""
			s.mu.Unlock()
			continue
		}
		if err != nil {
			s.Logger.Warn("where a server was seen not recorded", "server", id, "err", err)
			s.mu.Lock()
			s.lines[id].seenFrom = netip.AddrPort{}
			s.mu.Unlock()
			continue
		}
		if othersMustKnow {
			s.WakeOthers(orgID, id)
			s.Wake(id)
		}
	}
}

func (s *ServerSender) newlySeen(saw *Sighting) map[ServerID]OrganizationID {
	usable := saw.From.IsValid() && saw.From.Addr().IsGlobalUnicast()
	if !usable || saw.Key == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	newly := map[ServerID]OrganizationID{}
	now := time.Now()
	for id, line := range s.lines {
		if line.networkKey != saw.Key {
			continue
		}
		replayed := !saw.SentAt.After(line.lastSentAt) && now.Sub(line.lastSighting) < s.ReplayMemory
		if replayed {
			continue
		}
		line.lastSighting, line.lastSentAt = now, saw.SentAt
		if saw.From != line.seenFrom && !now.Before(line.nextSighting) {
			line.seenFrom, line.nextSighting = saw.From, now.Add(s.TellOthersWait)
			newly[id] = line.orgID
		}
	}
	return newly
}

func understoodReports(reports []*BaselineReport) []*BaselineReport {
	return slices.DeleteFunc(reports, func(r *BaselineReport) bool {
		return r == nil || !r.Item.Valid() || !r.Want.Valid() || !r.State.Valid()
	})
}

func (s *ServerSender) record(ctx context.Context, orgID OrganizationID, id ServerID, state *AppState) error {
	err := s.apps.RecordAppState(ctx, orgID, id, state)
	if ErrorCode(err) != ENOTFOUND {
		return err
	}
	if state.Phase != AppRemoved {
		s.Logger.Warn("a server has an app deploykit doesn't know", "server", id, "app", state.AppID, "phase", state.Phase)
	}
	return nil
}

func (s *ServerSender) newBackoff() *backoff {
	return &backoff{delay: s.RetryDelay, most: s.ResendInterval}
}

type backoff struct{ delay, most time.Duration }

func (b *backoff) next() time.Duration {
	wait := min(b.delay, b.most)
	b.delay = wait * 2
	return wait
}
