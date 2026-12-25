package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"strings"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/docker"
)

const (
	trialFiles = "apps"

	unusualPostgresPort = 6543
	unusualMySQLPort    = 3399

	firstTrialPort = 20000
	trialPorts     = 10_000

	trialStopTimeout    = 5 * time.Second
	deleteTimeout       = 2 * time.Minute
	domainPollPeriod    = time.Second
	crashLogLines       = 30
	followedLogLines    = 100
	readCrashTimeout    = 30 * time.Second
	domainPollTimeout   = 10 * time.Second
	stuckMigrationGrace = 5 * time.Second
)

var loopback = netip.MustParseAddr("127.0.0.1")

type startError struct {
	error
	timedOut bool
}

type trialEngine interface {
	deploykit.ContainerEngine

	FindVolumes(ctx context.Context, id deploykit.AppID) ([]string, error)
}

type trial struct {
	StartTimeout time.Duration
	Stage        func(string)
	Warn         func(string)
	Logs         func(services []string, logs string)

	engine       trialEngine
	template     *deploykit.Template
	answers      map[string]string
	id           deploykit.AppID
	facts        map[string]string
	values       map[string]string
	reservations []io.Closer
	runner       *deploykit.Reconciler
}

func newTrial(engine trialEngine, t *deploykit.Template, answers map[string]string) *trial {
	return &trial{
		StartTimeout: 5 * time.Minute,
		Stage:        func(string) {},
		Warn:         func(string) {},
		Logs:         func([]string, string) {},
		engine:       engine,
		template:     t,
		answers:      answers,
		id:           trialID(t.Slug),
	}
}

func trialID(slug string) deploykit.AppID {
	sum := sha256.Sum256([]byte("deployctl catalog run " + slug))
	return deploykit.AppID(sum[:16])
}

func openEngine(ctx context.Context, getenv func(string) string) (*docker.Engine, error) {
	files, err := trialFilesDir(getenv)
	if err != nil {
		return nil, err
	}
	host, err := docker.FindHost(getenv)
	if err != nil {
		return nil, err
	}
	logins, err := docker.FindLogins(getenv)
	if err != nil {
		return nil, err
	}
	engine := docker.NewEngine(host, files)
	engine.Logins = logins
	if err := engine.Open(); err != nil {
		return nil, err
	}
	if err := engine.Ping(ctx); err != nil {
		engine.Close()
		return nil, &adviceError{problem: "this needs Docker, and it doesn't answer on this computer", note: err.Error()}
	}
	return engine, nil
}

func trialFilesDir(getenv func(string) string) (string, error) {
	dir, err := cacheDir(getenv)
	return filepath.Join(dir, trialFiles), err
}

func cacheDir(getenv func(string) string) (string, error) {
	if dir := getenv("XDG_CACHE_HOME"); filepath.IsAbs(dir) {
		return filepath.Join(dir, "deployctl"), nil
	}
	home := getenv("HOME")
	if home == "" {
		return "", errors.New("deployctl keeps an app's files in your home directory while it runs, but HOME isn't set")
	}
	return filepath.Join(home, ".cache", "deployctl"), nil
}

func newReconciler(engine trialEngine) *deploykit.Reconciler {
	r := deploykit.NewReconciler(engine, savesNothing{}, savesNothing{})
	r.StopTimeout = trialStopTimeout
	return r
}

type savesNothing struct{}

func (savesNothing) LoadAppRecord(deploykit.AppID) (*deploykit.AppRecord, error) { return nil, nil }
func (savesNothing) SaveAppRecord(deploykit.AppID, *deploykit.AppRecord) error   { return nil }
func (savesNothing) DeleteAppRecord(deploykit.AppID) error                       { return nil }

func (savesNothing) FindSavedApps() ([]deploykit.AppID, error)               { return nil, nil }
func (savesNothing) LoadAppSpec(deploykit.AppID) (*deploykit.AppSpec, error) { return nil, nil }
func (savesNothing) SaveAppSpec(*deploykit.AppSpec) error                    { return nil }
func (savesNothing) DeleteAppSpec(deploykit.AppID) error                     { return nil }

func (a *trial) URL(domain string) string { return a.facts["domains."+domain+".url"] }

func (a *trial) Port(name string) string { return a.facts["ports."+name+".port"] }

func (a *trial) Value(variable string) string { return a.values[variable] }

func (a *trial) Open(ctx context.Context) error {
	left, err := isLeft(ctx, a.engine, a.id)
	if err != nil {
		return err
	}
	if left {
		return errAlreadyRunning(a.template)
	}
	ports, err := a.newFacts()
	if err != nil {
		return err
	}
	a.values, _ = a.template.NewValues(a.facts, a.answers, nil)
	spec := deploykit.NewAppSpec(a.id, deploykit.NewID[deploykit.Deployment](&deploykit.IDGenerator{}, time.Now()), a.template.Render(a.values), a.facts)
	spec.Ports = ports

	runner := newReconciler(a.engine)
	runner.StartTimeout = a.StartTimeout
	if err := runner.Open(); err != nil {
		return err
	}
	a.runner = runner
	if err := runner.Apply(ctx, &deploykit.ServerSpec{Apps: []*deploykit.AppSpec{spec}}); err != nil {
		return err
	}
	return a.waitUntilRunning(ctx)
}

func errAlreadyRunning(t *deploykit.Template) error {
	return &adviceError{
		problem: t.Name + " is already running, or was left behind",
		note:    "Stop it and delete its data",
		command: "deployctl catalog stop " + t.Slug,
	}
}

func isLeft(ctx context.Context, engine trialEngine, id deploykit.AppID) (bool, error) {
	containers, err := engine.FindContainers(ctx, id)
	if err != nil {
		return false, err
	}
	volumes, err := engine.FindVolumes(ctx, id)
	return len(containers)+len(volumes) > 0, err
}

func (a *trial) waitUntilRunning(ctx context.Context) error {
	var last *deploykit.AppState
	var deadline time.Time
	shown := ""
	show := func(stage string) {
		if stage != shown {
			shown = stage
			a.Stage(stage)
		}
	}
	errDecided := errors.New("running or failed")
	watchCtx, giveUp := context.WithCancel(ctx)
	defer giveUp()
	err := a.runner.WatchApps(watchCtx, func(states []*deploykit.AppState) error {
		if len(states) == 0 {
			return nil
		}
		last = states[len(states)-1]
		if last.Phase != deploykit.AppPulling && deadline.IsZero() {
			deadline = time.Now().Add(a.StartTimeout)
			time.AfterFunc(a.StartTimeout+stuckMigrationGrace, giveUp)
		}
		switch last.Phase {
		case deploykit.AppPulling:
			show("Downloading images")
		case deploykit.AppStarting:
			stage := "Starting " + a.template.Name
			if waiting := unready(last); len(waiting) > 0 {
				stage = "Waiting for " + strings.Join(waiting, ", ") + " to start"
			}
			show(stage)
		case deploykit.AppRunning, deploykit.AppFailed:
			return errDecided
		}
		if last.Problem != nil {
			return errDecided
		}
		return nil
	})
	if ctx.Err() == nil && watchCtx.Err() != nil {
		return a.explain(ctx, last, describeWaiting(last), true)
	}
	if !errors.Is(err, errDecided) {
		return err
	}
	if last.Problem != nil {
		return a.explain(ctx, last, a.describe(last), last.Problem.Code == deploykit.ProblemTimedOut)
	}

	for _, c := range last.Containers {
		if c.Status == deploykit.ContainerRunning {
			a.Warn(c.Name + " has no health check, so nothing tells when it is ready. Add a healthcheck to compose.yaml.")
		}
	}
	waitCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	for _, d := range a.template.Domains {
		if err := a.waitForDomain(waitCtx, d); err != nil {
			return a.explain(ctx, last, err.Error(), ctx.Err() == nil)
		}
	}
	return nil
}

func unready(state *deploykit.AppState) []string {
	var names []string
	for _, c := range state.Containers {
		if !c.Ready && c.Status != deploykit.ContainerWaiting {
			names = append(names, c.Name)
		}
	}
	return names
}

func (a *trial) describe(state *deploykit.AppState) string {
	p := state.Problem
	switch p.Code {
	case deploykit.ProblemExited:
		if p.ExitCode != nil {
			return fmt.Sprintf("%s ended with code %d", p.Container, *p.ExitCode)
		}
	case deploykit.ProblemOutOfMemory:
		return p.Container + " ran out of memory"
	case deploykit.ProblemUnhealthy:
		return p.Container + " is unhealthy, and others wait for it"
	case deploykit.ProblemTimedOut:
		return describeWaiting(state)
	case deploykit.ProblemNoEngine:
		return "Docker stopped answering: " + p.Detail
	case deploykit.ProblemImageNotFound, deploykit.ProblemImageDenied, deploykit.ProblemPullFailed:
		return "the images couldn't be pulled: " + p.Detail
	}
	if p.Container != "" {
		return p.Container + ": " + p.Detail
	}
	return p.Detail
}

func describeWaiting(state *deploykit.AppState) string {
	waiting := strings.Join(unready(state), ", ")
	if waiting == "" {
		waiting = "its services"
	}
	return waiting + " didn't get ready"
}

func (a *trial) explain(ctx context.Context, state *deploykit.AppState, problem string, timedOut bool) error {
	if ctx.Err() != nil {
		return errors.New(problem)
	}
	if timedOut {
		problem += " within " + strings.Replace(a.StartTimeout.String(), "m0s", "m", 1)
	}
	a.showCrashLogs(ctx, state)
	return &startError{fmt.Errorf("%s didn't start: %s", a.template.Name, problem), timedOut}
}

func (a *trial) showCrashLogs(ctx context.Context, state *deploykit.AppState) {
	ctx, cancel := context.WithTimeout(ctx, readCrashTimeout)
	defer cancel()
	var crashed, up []string
	for _, c := range state.Containers {
		if hasCrashed(c) {
			crashed = append(crashed, c.Name)
		} else if c.Status.Up() {
			up = append(up, c.Name)
		}
	}
	if len(crashed) == 0 {
		crashed = up
	}
	var logs []string
	for _, name := range crashed {
		a.runner.ReadLogs(ctx, a.id, deploykit.LogFilter{Container: name, Tail: crashLogLines}, func(line *deploykit.LogLine) error {
			text := line.Text
			if len(crashed) > 1 {
				text = name + columnGap + text
			}
			logs = append(logs, text)
			return nil
		})
	}
	if said := strings.TrimSpace(strings.Join(logs, "\n")); said != "" {
		a.Logs(crashed, said)
	}
}

func hasCrashed(c deploykit.ContainerState) bool {
	switch c.Status {
	case deploykit.ContainerRestarting, deploykit.ContainerUnhealthy:
		return true
	case deploykit.ContainerExited:
		return !c.Ready
	}
	return false
}

func (a *trial) waitForDomain(ctx context.Context, d deploykit.TemplateDomain) error {
	url := a.URL(d.Name)
	client := &http.Client{
		Timeout:       domainPollTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	shown := ""
	for {
		answer, short := "nothing answers on it", "doesn't answer yet"
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		if res, err := client.Do(req); err == nil {
			res.Body.Close()
			if res.StatusCode < 500 {
				return nil
			}
			answer, short = "it answers with "+res.Status, "answers with "+res.Status
		}
		problem := fmt.Sprintf("the domain %s goes to port %d of %s, and %s", d.Name, d.Port, d.Container, answer)
		if problem != shown {
			shown = problem
			a.Stage(fmt.Sprintf("Waiting for %s, port %d %s", d.Container, d.Port, short))
		}
		select {
		case <-ctx.Done():
			return errors.New(problem)
		case <-time.After(domainPollPeriod):
		}
	}
}

func (a *trial) Close() error {
	defer a.releasePorts()
	if a.runner == nil {
		return nil
	}
	a.Stage("Deleting " + a.template.Name + " and its data")
	if err := a.runner.Close(); err != nil {
		return err
	}
	a.runner = nil
	err := deleteTrial(context.Background(), a.engine, a.id)
	if err != nil {
		return &adviceError{
			problem: fmt.Sprintf("%s wasn't deleted completely\n%s", a.template.Name, err),
			note:    "Delete what is left and its data",
			command: "deployctl catalog stop " + a.template.Slug,
		}
	}
	return nil
}

func deleteTrial(ctx context.Context, engine trialEngine, id deploykit.AppID) error {
	ctx, cancel := context.WithTimeout(ctx, deleteTimeout)
	defer cancel()
	runner := newReconciler(engine)
	if err := runner.Open(); err != nil {
		return err
	}
	defer runner.Close()
	gone := &deploykit.AppSpec{AppID: id, Want: deploykit.WantRemoved, DeleteVolumes: true}
	if err := runner.Apply(ctx, &deploykit.ServerSpec{Apps: []*deploykit.AppSpec{gone}}); err != nil {
		return err
	}
	errRemoved := errors.New("removed")
	err := runner.WatchApps(ctx, func(states []*deploykit.AppState) error {
		for _, state := range states {
			if state.Phase == deploykit.AppRemoved {
				return errRemoved
			}
			if state.Problem != nil {
				return state.Problem
			}
		}
		return nil
	})
	if errors.Is(err, errRemoved) {
		return nil
	}
	return err
}

func (a *trial) newFacts() ([]deploykit.PortSpec, error) {
	var domains []deploykit.AppDomain
	var ports []deploykit.AppPort
	var holding []io.Closer
	defer func() {
		for _, c := range holding {
			c.Close()
		}
	}()

	for _, p := range a.template.Ports {
		port := p.Port
		if p.Fixed {
			c, err := listen(p.Protocol, port)
			onlyDockerMayBind := errors.Is(err, fs.ErrPermission)
			if err != nil && !onlyDockerMayBind {
				return nil, fmt.Errorf("the app needs %s port %d on this computer: %w", p.Protocol, port, err)
			}
			if err == nil {
				holding = append(holding, c)
			}
		} else {
			var err error
			if port, err = a.reservePort(p.Protocol); err != nil {
				return nil, err
			}
		}
		ports = append(ports, deploykit.AppPort{Name: p.Name, Protocol: p.Protocol, HostPort: port})
	}
	for _, d := range a.template.Domains {
		port, err := a.reservePort(deploykit.ProtocolTCP)
		if err != nil {
			return nil, err
		}
		domains = append(domains, deploykit.AppDomain{Name: d.Name, Host: "localhost", HostPort: port})
	}
	facts, published := a.template.Publish(domains, ports, loopback)
	for _, n := range a.template.Needs {
		port := unusualMySQLPort
		if n.Engine == deploykit.EnginePostgres {
			port = unusualPostgresPort
		}
		maps.Copy(facts, n.NewFacts(port))
	}
	a.facts = facts
	return published, nil
}

func (a *trial) reservePort(protocol deploykit.Protocol) (int, error) {
	unused := deploykit.ProtocolUDP
	if protocol == deploykit.ProtocolUDP {
		unused = deploykit.ProtocolTCP
	}
	for _, i := range rand.Perm(trialPorts) {
		port := firstTrialPort + i
		reservation, err := listen(unused, port)
		if err != nil {
			continue
		}
		free, err := listen(protocol, port)
		if err != nil {
			reservation.Close()
			continue
		}
		free.Close()
		a.reservations = append(a.reservations, reservation)
		return port, nil
	}
	return 0, fmt.Errorf("no %s port from %d to %d is free on this computer", protocol, firstTrialPort, firstTrialPort+trialPorts-1)
}

func (a *trial) releasePorts() {
	for _, r := range a.reservations {
		r.Close()
	}
	a.reservations = nil
}

func listen(protocol deploykit.Protocol, port int) (io.Closer, error) {
	address := netip.AddrPortFrom(loopback, uint16(port)).String()
	if protocol == deploykit.ProtocolUDP {
		return net.ListenPacket("udp4", address)
	}
	return net.Listen("tcp4", address)
}
