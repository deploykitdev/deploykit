package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/deploykitdev/deploykit"
)

const (
	projectPrefix = "deployctl-"
	pollInterval  = time.Second
	stopTimeout   = 2 * time.Minute
	shownLogLines = "30"
)

var errStartTimeout = errors.New("timed out")

type LeftoverError struct {
	Problem string
	Remedy  string
	Command string
}

func (e *LeftoverError) Error() string { return e.Problem + ". " + e.Remedy + ": " + e.Command }

type StartError struct{ err error }

func (e *StartError) Error() string { return e.err.Error() }
func (e *StartError) Unwrap() error { return e.err }

type App struct {
	StartTimeout time.Duration
	Stage        func(string)
	Warn         func(string)
	Logs         func(services []string, logs string)

	template *deploykit.Template
	answers  map[string]string
	facts    map[string]string
	values   map[string]string
	dir      string
}

func NewApp(t *deploykit.Template, answers map[string]string) *App {
	return &App{
		StartTimeout: 5 * time.Minute,
		Stage:        func(string) {},
		Warn:         func(string) {},
		Logs:         func([]string, string) {},
		template:     t,
		answers:      answers,
	}
}

func (a *App) Project() string { return projectPrefix + a.template.Slug }

func (a *App) URL(domain string) string { return a.facts["domains."+domain+".url"] }

func (a *App) Port(name string) string { return a.facts["ports."+name+".port"] }

func (a *App) Value(variable string) string { return a.values[variable] }

func (a *App) Open(ctx context.Context) error {
	if err := exec.CommandContext(ctx, "docker", "compose", "version").Run(); err != nil {
		return errors.New("this needs Docker, and docker compose doesn't work on this computer")
	}
	if err := a.refuseLeftovers(ctx); err != nil {
		return err
	}
	var err error
	if a.facts, err = newFacts(a.template); err != nil {
		return err
	}
	a.values = a.template.NewValues(a.facts, a.answers)

	if a.dir, err = os.MkdirTemp("", a.Project()+"-"); err != nil {
		return err
	}
	if err := writeProject(a.dir, a.template.Render(a.values), a.facts); err != nil {
		return err
	}
	a.Stage("Downloading images")
	if err := a.do(ctx, "pull", "--policy", "missing"); err != nil {
		return fmt.Errorf("the images couldn't be pulled: %w", err)
	}

	ctx, cancel := context.WithTimeoutCause(ctx, a.StartTimeout, errStartTimeout)
	defer cancel()
	a.Stage("Starting " + a.template.Name)
	if err := a.do(ctx, "up", "--detach"); err != nil {
		if ctx.Err() != nil {
			err = errors.New("its services weren't ready")
		}
		return a.explain(ctx, err)
	}
	if err := a.waitForServices(ctx); err != nil {
		return a.explain(ctx, err)
	}
	for _, d := range a.template.Domains {
		if err := a.waitForDomain(ctx, d); err != nil {
			return a.explain(ctx, err)
		}
	}
	return nil
}

func (a *App) Close() error {
	if a.dir == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), stopTimeout)
	defer cancel()
	a.Stage("Deleting " + a.template.Name + " and its data")
	out, err := a.compose(ctx, "down", "--volumes", "--timeout", "5").CombinedOutput()
	if err != nil {
		err = &LeftoverError{
			Problem: fmt.Sprintf("%s wasn't deleted completely (%v)\n%s", a.template.Name, err, bytes.TrimSpace(out)),
			Remedy:  "Delete what is left and its data",
			Command: a.removeCommand(),
		}
	}
	err = errors.Join(err, os.RemoveAll(a.dir))
	a.dir = ""
	return err
}

func (a *App) removeCommand() string {
	return "docker compose -p " + a.Project() + " down --volumes"
}

func (a *App) refuseLeftovers(ctx context.Context) error {
	filter := "label=com.docker.compose.project=" + a.Project()
	for _, args := range [][]string{
		{"ps", "--all", "--quiet", "--filter", filter},
		{"volume", "ls", "--quiet", "--filter", filter},
	} {
		out, err := exec.CommandContext(ctx, "docker", args...).Output()
		if err != nil {
			return dockerError(err)
		}
		if len(bytes.TrimSpace(out)) > 0 {
			return &LeftoverError{
				Problem: a.template.Name + " is already running, or was left behind",
				Remedy:  "Stop the other run with Ctrl-C, or delete what is left and its data",
				Command: a.removeCommand(),
			}
		}
	}
	return nil
}

func dockerError(err error) error {
	var exit *exec.ExitError
	if errors.As(err, &exit) && len(exit.Stderr) > 0 {
		return errors.New(strings.TrimSpace(string(exit.Stderr)))
	}
	return fmt.Errorf("docker: %w", err)
}

func (a *App) compose(ctx context.Context, args ...string) *exec.Cmd {
	args = append([]string{"compose", "--progress", "quiet", "--project-name", a.Project(), "--file", filepath.Join(a.dir, projectFile)}, args...)
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 10 * time.Second
	return cmd
}

func (a *App) do(ctx context.Context, args ...string) error {
	out, err := a.compose(ctx, args...).CombinedOutput()
	said := slices.Compact(strings.Split(strings.TrimSpace(string(out)), "\n"))
	if err == nil || said[0] == "" {
		return err
	}
	return errors.New(strings.Join(said, "\n"))
}

type state struct {
	Service  string
	State    string
	Health   string
	ExitCode int
}

func (s state) crashed() bool {
	return s.State == "restarting" || s.State == "dead" || s.Health == "unhealthy" || s.State == "exited" && s.ExitCode != 0
}

func (a *App) states(ctx context.Context) ([]state, error) {
	out, err := a.compose(ctx, "ps", "--all", "--format", "json").Output()
	if err != nil {
		return nil, dockerError(err)
	}
	return parseStates(out)
}

func parseStates(out []byte) ([]state, error) {
	var states []state
	for d := json.NewDecoder(bytes.NewReader(out)); ; {
		var s state
		if err := d.Decode(&s); errors.Is(err, io.EOF) {
			return states, nil
		} else if err != nil {
			return nil, fmt.Errorf("read docker compose ps: %w", err)
		}
		states = append(states, s)
	}
}

func (a *App) waitForServices(ctx context.Context) error {
	shown := ""
	for {
		states, err := a.states(ctx)
		if ctx.Err() != nil && shown != "" {
			return errors.New(shown + " wasn't ready")
		}
		if err != nil {
			return err
		}
		waiting, err := unready(a.template, states)
		if err != nil {
			return err
		}
		if len(waiting) == 0 {
			a.warnUnchecked(states)
			return nil
		}
		if names := strings.Join(waiting, ", "); names != shown {
			shown = names
			a.Stage("Waiting for " + names + " to start")
		}
		if err := sleep(ctx); err != nil {
			return errors.New(shown + " wasn't ready")
		}
	}
}

func unready(t *deploykit.Template, states []state) ([]string, error) {
	var waiting []string
	for _, c := range t.Containers {
		i := slices.IndexFunc(states, func(s state) bool { return s.Service == c.Name })
		switch {
		case i < 0:
			waiting = append(waiting, c.Name)
		case c.RunOnce && states[i].State == "exited":
			if code := states[i].ExitCode; code != 0 {
				return nil, fmt.Errorf("%s ended with code %d", c.Name, code)
			}
		case c.RunOnce || states[i].State != "running" || states[i].Health != "healthy" && (states[i].Health != "" || c.HealthCheck != nil):
			waiting = append(waiting, c.Name)
		}
	}
	return waiting, nil
}

func (a *App) warnUnchecked(states []state) {
	for _, s := range states {
		if s.State == "running" && s.Health == "" {
			a.Warn(s.Service + " has no health check, so nothing tells when it is ready. Add a healthcheck to compose.yaml.")
		}
	}
}

func (a *App) waitForDomain(ctx context.Context, d deploykit.TemplateDomain) error {
	url := a.URL(d.Name)
	client := &http.Client{
		Timeout:       10 * time.Second,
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
		if err := sleep(ctx); err != nil {
			return errors.New(problem)
		}
	}
}

func sleep(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-time.After(pollInterval):
		return nil
	}
}

func (a *App) explain(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return err
	}
	if errors.Is(context.Cause(ctx), errStartTimeout) {
		err = fmt.Errorf("%w within %s", err, shortDuration(a.StartTimeout))
	}
	err = &StartError{fmt.Errorf("%s didn't start: %w", a.template.Name, err)}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	states, statesErr := a.states(ctx)
	if statesErr != nil {
		return err
	}
	var crashed, running []string
	for _, s := range states {
		if s.crashed() {
			crashed = append(crashed, s.Service)
		} else if s.State == "running" {
			running = append(running, s.Service)
		}
	}
	if len(crashed) == 0 {
		crashed = running
	}
	if len(crashed) > 0 {
		args := []string{"logs", "--no-color", "--tail", shownLogLines}
		if len(crashed) == 1 {
			args = append(args, "--no-log-prefix")
		}
		if logs, _ := a.compose(ctx, append(args, crashed...)...).Output(); len(bytes.TrimSpace(logs)) > 0 {
			a.Logs(crashed, string(bytes.TrimSpace(logs)))
		}
	}
	return err
}

func shortDuration(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	return s
}

func findPorts(t *deploykit.Template) (map[string]string, error) {
	ports := map[string]string{}
	var holding []io.Closer
	defer func() {
		for _, c := range holding {
			c.Close()
		}
	}()
	hold := func(protocol deploykit.Protocol, port int) (string, error) {
		c, address, err := listen(protocol, port)
		if err != nil {
			return "", err
		}
		holding = append(holding, c)
		_, number, err := net.SplitHostPort(address.String())
		return number, err
	}

	for _, p := range t.Ports {
		wanted := 0
		if p.Fixed {
			wanted = p.Port
		}
		port, err := hold(p.Protocol, wanted)
		onlyDockerMayBind := p.Fixed && errors.Is(err, fs.ErrPermission)
		if onlyDockerMayBind {
			port, err = strconv.Itoa(wanted), nil
		}
		if err != nil {
			return nil, fmt.Errorf("the app needs %s port %d on this computer: %w", p.Protocol, wanted, err)
		}
		ports["ports."+p.Name+".port"] = port
	}
	for _, d := range t.Domains {
		port, err := hold(deploykit.ProtocolTCP, 0)
		if err != nil {
			return nil, err
		}
		ports["domains."+d.Name+".port"] = port
	}
	return ports, nil
}

func listen(protocol deploykit.Protocol, port int) (io.Closer, net.Addr, error) {
	address := fmt.Sprintf("127.0.0.1:%d", port)
	if protocol == deploykit.ProtocolUDP {
		c, err := net.ListenPacket("udp4", address)
		if err != nil {
			return nil, nil, err
		}
		return c, c.LocalAddr(), nil
	}
	l, err := net.Listen("tcp4", address)
	if err != nil {
		return nil, nil, err
	}
	return l, l.Addr(), nil
}
