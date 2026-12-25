package deploykit

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

type AppSender struct {
	agents AgentService
	apps   ServerAppService

	RetryDelay     time.Duration
	ResendInterval time.Duration

	Logger *slog.Logger

	mu       sync.Mutex
	lines    map[ServerID]*serverLine
	problems map[ServerID]*Error
}

type serverLine struct {
	serving chan struct{}
	changed chan struct{}
}

func (l *serverLine) forgetChanges() {
	select {
	case <-l.changed:
	default:
	}
}

func NewAppSender(agents AgentService, apps ServerAppService) *AppSender {
	return &AppSender{
		agents:         agents,
		apps:           apps,
		RetryDelay:     5 * time.Second,
		ResendInterval: 5 * time.Minute,
		Logger:         slog.New(slog.DiscardHandler),
		lines:          map[ServerID]*serverLine{},
		problems:       map[ServerID]*Error{},
	}
}

func (s *AppSender) line(id ServerID) *serverLine {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lines[id] == nil {
		s.lines[id] = &serverLine{serving: make(chan struct{}, 1), changed: make(chan struct{}, 1)}
	}
	return s.lines[id]
}

func (s *AppSender) Wake(id ServerID) {
	select {
	case s.line(id).changed <- struct{}{}:
	default:
	}
}

func (s *AppSender) Problem(id ServerID) *Error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.problems[id]
}

func (s *AppSender) setProblem(id ServerID, err error) {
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

func (s *AppSender) ServeSession(ctx context.Context, orgID OrganizationID, id ServerID) {
	line := s.line(id)
	select {
	case line.serving <- struct{}{}:
	case <-ctx.Done():
		return
	}
	defer func() { <-line.serving }()
	defer s.setProblem(id, nil)
	line.forgetChanges()
	var watch sync.WaitGroup
	defer watch.Wait()

	watching := false
	retry := s.newBackoff()
	for ctx.Err() == nil {
		spec, err := s.apps.FindServerSpec(ctx, orgID, id)
		if err == nil && len(spec.Apps) > 0 {
			if !watching {
				watching = true
				watch.Go(func() { s.watch(ctx, orgID, id) })
			}
			err = s.agents.Apps(orgID, id).Apply(ctx, spec)
		}
		wait := s.ResendInterval
		if ctx.Err() == nil {
			s.setProblem(id, err)
		}
		if err == nil {
			retry = s.newBackoff()
		} else if ctx.Err() == nil {
			wait = retry.next()
			s.Logger.Warn("apps not sent to their server", "server", id, "retry", wait, "err", err)
		}
		select {
		case <-ctx.Done():
		case <-line.changed:
			retry = s.newBackoff()
		case <-time.After(wait):
		}
	}
}

func (s *AppSender) watch(ctx context.Context, orgID OrganizationID, id ServerID) {
	retry := s.newBackoff()
	for ctx.Err() == nil {
		err := s.agents.Apps(orgID, id).WatchApps(ctx, func(states []*AppState) error {
			for _, state := range states {
				if err := s.record(ctx, orgID, id, state); err != nil {
					return err
				}
				retry = s.newBackoff()
			}
			return nil
		})
		if ctx.Err() != nil {
			return
		}
		wait := retry.next()
		s.Logger.Warn("a server's apps aren't watched", "server", id, "retry", wait, "err", err)
		pause(ctx, wait)
	}
}

func (s *AppSender) record(ctx context.Context, orgID OrganizationID, id ServerID, state *AppState) error {
	err := s.apps.RecordAppState(ctx, orgID, id, state)
	if ErrorCode(err) != ENOTFOUND {
		return err
	}
	if state.Phase != AppRemoved {
		s.Logger.Warn("a server has an app deploykit doesn't know", "server", id, "app", state.AppID, "phase", state.Phase)
	}
	return nil
}

func (s *AppSender) newBackoff() *backoff {
	return &backoff{delay: s.RetryDelay, most: s.ResendInterval}
}

type backoff struct{ delay, most time.Duration }

func (b *backoff) next() time.Duration {
	wait := min(b.delay, b.most)
	b.delay = wait * 2
	return wait
}
