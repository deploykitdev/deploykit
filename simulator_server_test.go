package deploykit_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/deploykitdev/deploykit"
)

type simServer struct {
	scenario scenario
	program  func(*deploykit.TemplateContainer) simProgram
	began    time.Time

	mu            sync.Mutex
	containers    []*simContainer
	made          map[string]int
	calls         map[string]int
	images        map[string]bool
	dockerAway    bool
	diskFull      bool
	faultsAreOver bool
	record        []byte
	proxy         simProxy
	specs         map[deploykit.AppID][]byte
	changed       func(deploykit.AppID)

	rules   *simRules
	trace   []string
	changes int
}

type simContainer struct {
	deploykit.Container
	spec   *deploykit.TemplateContainer
	starts int
}

type simProgram struct {
	becomes  deploykit.ContainerStatus
	exitCode int
	atMost   time.Duration
}

func newSimServer(s scenario, program func(*deploykit.TemplateContainer) simProgram) *simServer {
	return &simServer{
		scenario: s, program: program, began: time.Now(),
		specs: map[deploykit.AppID][]byte{},
		made:  map[string]int{}, calls: map[string]int{}, images: map[string]bool{},
		rules: newSimRules(),
		proxy: simProxy{leftAt: map[string]time.Time{}},
	}
}

func (s *simServer) sayLocked(format string, args ...any) {
	s.trace = append(s.trace, fmt.Sprintf("%14.6fs  ", time.Since(s.began).Seconds())+fmt.Sprintf(format, args...))
}

func (s *simServer) notifyLocked(id deploykit.AppID) {
	if s.changed != nil && !s.dockerAway {
		s.changed(id)
	}
}

func (s *simServer) faultLocked(call string) simFault {
	if s.faultsAreOver {
		return ""
	}
	return s.scenario.faults[call]
}

func (s *simServer) findLocked(id string) *simContainer {
	i := slices.IndexFunc(s.containers, func(c *simContainer) bool { return c.ID == id })
	if i < 0 {
		return nil
	}
	return s.containers[i]
}

func (s *simServer) upLocked() []*simContainer {
	return slices.DeleteFunc(slices.Clone(s.containers), func(c *simContainer) bool { return !c.Status.Up() })
}

func (s *simServer) startLocked(c *simContainer) {
	c.starts++
	c.Status, c.StartedAt, c.ExitCode = deploykit.ContainerRunning, time.Now(), nil
	if c.spec.HealthCheck != nil {
		c.Status = deploykit.ContainerStarting
	}
	s.rules.onStart(s, c)
	s.notifyLocked(c.AppID)

	program, start := s.program(c.spec), c.starts
	if program.becomes == c.Status {
		return
	}
	takes := s.scenario.between(time.Second, max(program.atMost, 5*time.Second), fmt.Sprintf("run %s #%d", c.ID, start))
	go func() {
		time.Sleep(takes)
		s.mu.Lock()
		defer s.mu.Unlock()
		if c.starts != start || !c.Status.Up() {
			return
		}
		c.Status = program.becomes
		switch c.Status {
		case deploykit.ContainerExited:
			c.ExitCode = &program.exitCode
			s.rules.onEnd(c)
		case deploykit.ContainerRestarting:
			c.ExitCode, c.Restarts = &program.exitCode, 1
		}
		s.sayLocked("%s is %s", c, c.Status)
		s.notifyLocked(c.AppID)
	}()
}

func (s *simServer) haltLocked(c *simContainer, exitCode int) {
	c.starts++
	c.Status, c.ExitCode = deploykit.ContainerExited, &exitCode
	s.notifyLocked(c.AppID)
}

func (s *simServer) deleteLocked(c *simContainer) {
	s.containers = slices.DeleteFunc(s.containers, func(x *simContainer) bool { return x == c })
	s.notifyLocked(c.AppID)
}

func (c *simContainer) String() string { return c.ID + " (" + c.spec.Image + ")" }

type simAgent struct {
	server *simServer
	dead   bool
}

var (
	_ deploykit.ContainerEngine = (*simAgent)(nil)
	_ deploykit.AppRecordStore  = (*simAgent)(nil)
	_ deploykit.AppSpecStore    = (*simAgent)(nil)
)

func (a *simAgent) call(ctx context.Context, action string, atMost time.Duration, effect func() error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s := a.server
	s.mu.Lock()
	s.calls[action]++
	call := simCall(action, s.calls[action])
	neverArrived := a.dead || s.dockerAway
	s.mu.Unlock()

	time.Sleep(s.scenario.between(time.Millisecond, atMost, call))
	s.mu.Lock()
	defer s.mu.Unlock()
	fault := s.faultLocked(call)
	if neverArrived || s.dockerAway || fault == simCallFails {
		return errDown
	}
	err := effect()
	s.changes++
	s.sayLocked("%s: %v %s", call, err, fault)
	if a.dead || fault == simAnswerLost {
		return errDown
	}
	return err
}

func (a *simAgent) FindContainers(ctx context.Context, id deploykit.AppID) ([]*deploykit.Container, error) {
	s := a.server
	s.mu.Lock()
	listed := slices.Clone(s.containers)
	away := a.dead || s.dockerAway
	s.mu.Unlock()
	time.Sleep(time.Millisecond)

	var found []*deploykit.Container
	for _, c := range listed {
		time.Sleep(time.Millisecond)
		s.mu.Lock()
		away = away || a.dead || s.dockerAway
		if c.AppID == id && s.findLocked(c.ID) != nil {
			inspected := c.Container
			found = append(found, &inspected)
		}
		s.mu.Unlock()
	}
	if away {
		return nil, errDown
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rules.onShown(found)
	return found, nil
}

func (a *simAgent) WatchContainers(ctx context.Context, changed func(deploykit.AppID)) error {
	a.server.mu.Lock()
	a.server.changed = changed
	a.server.mu.Unlock()
	<-ctx.Done()
	return ctx.Err()
}

func (a *simAgent) PullImage(ctx context.Context, image string) error {
	s := a.server
	s.mu.Lock()
	there := s.images[image] && !a.dead && !s.dockerAway
	s.mu.Unlock()
	if there {
		time.Sleep(time.Millisecond)
		return nil
	}
	return a.call(ctx, "pull "+image, 4*time.Second, func() error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		s.images[image] = true
		return nil
	})
}

func (a *simAgent) CreateContainer(ctx context.Context, app *deploykit.AppSpec, name string) (*deploykit.Container, error) {
	s := a.server
	spec := app.Container(name)
	hash := app.ContainerHash(spec)
	var created deploykit.Container
	err := a.call(ctx, "create "+name, 500*time.Millisecond, func() error {
		for _, c := range s.containers {
			if c.AppID == app.AppID && c.Name == name && c.Hash == hash {
				created = c.Container
				return nil
			}
		}
		s.made[name]++
		c := &simContainer{spec: spec, Container: deploykit.Container{
			ID: fmt.Sprintf("%s-%d", name, s.made[name]), AppID: app.AppID, DeploymentID: app.DeploymentID, Name: name, Hash: hash,
			Ports: app.PortsOf(name), Volumes: writtenBy(spec), Status: deploykit.ContainerCreated, CreatedAt: time.Now(),
		}}
		s.rules.onCreate(c)
		s.rules.checkNotRetried(s, c, app.DeploymentID)
		s.containers = append(s.containers, c)
		created = c.Container
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &created, nil
}

func (a *simAgent) StartContainer(ctx context.Context, c *deploykit.Container) error {
	s := a.server
	s.mu.Lock()
	deployment := s.rules.deployment
	s.mu.Unlock()
	err := a.call(ctx, "start "+c.ID, 500*time.Millisecond, func() error {
		x := s.findLocked(c.ID)
		if x == nil {
			return &deploykit.AppProblem{Code: deploykit.ProblemContainerGone}
		}
		if x.Status.Up() {
			return nil
		}
		for _, other := range s.upLocked() {
			for _, port := range other.Ports {
				if slices.ContainsFunc(x.Ports, func(p deploykit.PortSpec) bool { return p.HostPort == port.HostPort && p.Protocol == port.Protocol }) {
					return &deploykit.AppProblem{Code: deploykit.ProblemPortTaken}
				}
			}
		}
		s.rules.checkNotRetried(s, x, deployment)
		s.startLocked(x)
		return nil
	})
	if errors.Is(err, errDown) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.rules.onStartUnanswered(c)
	}
	return err
}

func (a *simAgent) StopContainer(ctx context.Context, c *deploykit.Container, timeout time.Duration) error {
	s := a.server
	s.mu.Lock()
	wanted := s.rules.want
	s.mu.Unlock()
	return a.call(ctx, "stop "+c.ID, max(timeout, 2*time.Millisecond), func() error {
		if x := s.findLocked(c.ID); x != nil && x.Status.Up() {
			s.rules.onStop(s, x)
			if wanted == deploykit.WantStopped {
				s.rules.onCutShort(x)
			}
			s.haltLocked(x, 143)
		}
		return nil
	})
}

func (a *simAgent) DeleteContainer(ctx context.Context, c *deploykit.Container) error {
	s := a.server
	return a.call(ctx, "delete "+c.ID, 500*time.Millisecond, func() error {
		if x := s.findLocked(c.ID); x != nil {
			s.rules.onDelete(s, x)
			s.deleteLocked(x)
		}
		return nil
	})
}

func (a *simAgent) DeleteNetworkAndFiles(ctx context.Context, id deploykit.AppID) error {
	return a.call(ctx, "delete network", time.Second, func() error {
		if slices.ContainsFunc(a.server.upLocked(), func(c *simContainer) bool { return c.AppID == id }) {
			return &deploykit.AppProblem{Code: deploykit.ProblemRefused, Detail: "network has active endpoints"}
		}
		return nil
	})
}

func (a *simAgent) DeleteVolumes(ctx context.Context, id deploykit.AppID) error {
	s := a.server
	return a.call(ctx, "delete volumes", time.Second, func() error {
		if slices.ContainsFunc(s.containers, func(c *simContainer) bool { return c.AppID == id && len(c.Volumes) > 0 }) {
			return &deploykit.AppProblem{Code: deploykit.ProblemRefused, Detail: "volume is in use"}
		}
		s.rules.onDeleteVolumes(s)
		return nil
	})
}

func (a *simAgent) ReadLogs(context.Context, *deploykit.Container, deploykit.LogFilter, func(*deploykit.LogLine) error) error {
	return nil
}

func (a *simAgent) LoadAppRecord(deploykit.AppID) (*deploykit.AppRecord, error) {
	a.server.mu.Lock()
	defer a.server.mu.Unlock()
	return a.server.savedLocked(), nil
}

func (s *simServer) savedLocked() *deploykit.AppRecord {
	if s.record == nil {
		return nil
	}
	var record deploykit.AppRecord
	if err := json.Unmarshal(s.record, &record); err != nil {
		panic(err)
	}
	return &record
}

func (a *simAgent) SaveAppRecord(_ deploykit.AppID, record *deploykit.AppRecord) error {
	s := a.server
	time.Sleep(time.Millisecond)
	s.mu.Lock()
	defer s.mu.Unlock()
	if a.dead {
		return errDown
	}
	s.calls["save record"]++
	call := simCall("save record", s.calls["save record"])
	if s.diskFull || s.faultLocked(call) != "" {
		s.rules.onSave(s, false)
		return syscall.ENOSPC
	}
	b, err := json.Marshal(record)
	if err != nil {
		panic(err)
	}
	s.record = b
	s.rules.onSave(s, true)
	s.sayLocked("%s: %s", call, s.rules.describe(record))
	return nil
}

func (a *simAgent) DeleteAppRecord(deploykit.AppID) error {
	a.server.mu.Lock()
	defer a.server.mu.Unlock()
	if a.dead {
		return errDown
	}
	a.server.record = nil
	return nil
}

func (a *simAgent) FindSavedApps() ([]deploykit.AppID, error) {
	a.server.mu.Lock()
	defer a.server.mu.Unlock()
	return slices.Collect(maps.Keys(a.server.specs)), nil
}

func (a *simAgent) LoadAppSpec(id deploykit.AppID) (*deploykit.AppSpec, error) {
	a.server.mu.Lock()
	defer a.server.mu.Unlock()
	var spec deploykit.AppSpec
	return &spec, json.Unmarshal(a.server.specs[id], &spec)
}

func (a *simAgent) SaveAppSpec(spec *deploykit.AppSpec) error {
	a.server.mu.Lock()
	defer a.server.mu.Unlock()
	b, err := json.Marshal(spec)
	a.server.specs[spec.AppID] = b
	return err
}

func (a *simAgent) DeleteAppSpec(id deploykit.AppID) error {
	a.server.mu.Lock()
	defer a.server.mu.Unlock()
	delete(a.server.specs, id)
	return nil
}

func runShop(c *deploykit.TemplateContainer) simProgram {
	_, version, _ := strings.Cut(c.Image, ":")
	switch {
	case version == "bad"+c.Name && c.RunOnce:
		return simProgram{becomes: deploykit.ContainerExited, exitCode: 3}
	case version == "bad"+c.Name:
		return simProgram{becomes: deploykit.ContainerRestarting, exitCode: 1}
	case version == "slow" && c.Name == "web":
		return simProgram{becomes: deploykit.ContainerUnhealthy}
	case c.RunOnce:
		return simProgram{becomes: deploykit.ContainerExited, atMost: 10 * time.Minute}
	case c.HealthCheck != nil:
		return simProgram{becomes: deploykit.ContainerHealthy}
	}
	return simProgram{becomes: deploykit.ContainerRunning}
}
