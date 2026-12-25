package enginetest

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
)

const Image = "busybox:1.37"

type Program string

const (
	StaysUp      Program = "exec sleep 600"
	EndsWell     Program = "exit 0"
	EndsBadly    Program = "exit 3"
	HealthyCheck Program = "true"
	FailingCheck Program = "false"
)

type Promise struct {
	Name string
	Keep func(t *testing.T, engine deploykit.ContainerEngine)
}

func Promises() []Promise {
	return []Promise{
		{"CreateTwiceIsOneContainer", createTwiceIsOneContainer},
		{"CreatedIsNotUp", createdIsNotUp},
		{"StartTwiceIsNoError", startTwiceIsNoError},
		{"StartAgainKeepsContainer", startAgainKeepsContainer},
		{"StartDeletedIsGone", startDeletedIsGone},
		{"StopIsAlwaysAllowed", stopIsAlwaysAllowed},
		{"DeleteIsAlwaysAllowed", deleteIsAlwaysAllowed},
		{"RunOnceEnds", runOnceEnds},
		{"CrashLoopShows", crashLoopShows},
		{"HealthIsFollowed", healthIsFollowed},
		{"TakenPortIsRefused", takenPortIsRefused},
		{"KnowsVolumesItWrites", knowsVolumesItWrites},
		{"UsedNetworkAndVolumesAreKept", usedNetworkAndVolumesAreKept},
		{"FindsOnlyItsApp", findsOnlyItsApp},
		{"ChangesAreTold", changesAreTold},
	}
}

func createTwiceIsOneContainer(t *testing.T, engine deploykit.ContainerEngine) {
	app := newApp(t, engine, StaysUp)
	first, second := mustCreate(t, engine, app), mustCreate(t, engine, app)
	if first.ID != second.ID || first.Hash != app.ContainerHash(app.Container("web")) {
		t.Errorf("first=%+v second=%+v", first, second)
	}
}

func createdIsNotUp(t *testing.T, engine deploykit.ContainerEngine) {
	app := newApp(t, engine, StaysUp)
	mustCreate(t, engine, app)
	if c := mustFind(t, engine, app); c.Status != deploykit.ContainerCreated || c.ExitCode != nil {
		t.Errorf("container=%+v", c)
	}
}

func startTwiceIsNoError(t *testing.T, engine deploykit.ContainerEngine) {
	app := newApp(t, engine, StaysUp)
	c := mustStart(t, engine, app)
	began := mustFind(t, engine, app).StartedAt
	if err := engine.StartContainer(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	if again := mustFind(t, engine, app); !again.StartedAt.Equal(began) || again.Status != deploykit.ContainerRunning {
		t.Errorf("container=%+v, want it running since %s", again, began)
	}
}

func startAgainKeepsContainer(t *testing.T, engine deploykit.ContainerEngine) {
	app := newApp(t, engine, StaysUp)
	c := mustStart(t, engine, app)
	mustStop(t, engine, c)
	if stopped := mustFind(t, engine, app); stopped.Status != deploykit.ContainerExited || stopped.ExitCode == nil || *stopped.ExitCode == 0 {
		t.Errorf("stopped=%+v", stopped)
	}
	if err := engine.StartContainer(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	if again := mustFind(t, engine, app); again.ID != c.ID || again.Status != deploykit.ContainerRunning || again.ExitCode != nil {
		t.Errorf("container=%+v", again)
	}
}

func startDeletedIsGone(t *testing.T, engine deploykit.ContainerEngine) {
	app := newApp(t, engine, StaysUp)
	c := mustCreate(t, engine, app)
	mustDelete(t, engine, c)
	mustRefuse(t, engine.StartContainer(t.Context(), c), deploykit.ProblemContainerGone)
}

func stopIsAlwaysAllowed(t *testing.T, engine deploykit.ContainerEngine) {
	app := newApp(t, engine, StaysUp)
	c := mustCreate(t, engine, app)
	mustStop(t, engine, c)
	if found := mustFind(t, engine, app); found.Status != deploykit.ContainerCreated {
		t.Errorf("stopping what never started made it %s", found.Status)
	}
	mustStart(t, engine, app)
	mustStop(t, engine, c)
	mustStop(t, engine, c)
	mustDelete(t, engine, c)
	mustStop(t, engine, c)
}

func deleteIsAlwaysAllowed(t *testing.T, engine deploykit.ContainerEngine) {
	app := newApp(t, engine, StaysUp)
	c := mustStart(t, engine, app)
	mustDelete(t, engine, c)
	if found := mustFindAll(t, engine, app); len(found) > 0 {
		t.Errorf("found=%v", found)
	}
	mustDelete(t, engine, c)
	if again := mustCreate(t, engine, app); again.ID == c.ID {
		t.Error("a deleted container came back")
	}
}

func runOnceEnds(t *testing.T, engine deploykit.ContainerEngine) {
	for program, code := range map[Program]int{EndsWell: 0, EndsBadly: 3} {
		app := newApp(t, engine, program)
		app.Containers[0].RunOnce = true
		mustStart(t, engine, app)
		c := mustBecome(t, engine, app, deploykit.ContainerExited)
		if c.ExitCode == nil || *c.ExitCode != code || c.Restarts != 0 {
			t.Errorf("%s: container=%+v", program, c)
		}
		deleteApp(t, engine, app)
	}
}

func crashLoopShows(t *testing.T, engine deploykit.ContainerEngine) {
	app := newApp(t, engine, EndsBadly)
	mustStart(t, engine, app)
	c := mustBecome(t, engine, app, deploykit.ContainerRestarting)
	if c.ExitCode == nil || *c.ExitCode != 3 {
		t.Errorf("container=%+v", c)
	}
	waitFor(t, "a restart", func() bool { return mustFind(t, engine, app).Restarts > 0 })
}

func healthIsFollowed(t *testing.T, engine deploykit.ContainerEngine) {
	const neverDuringTheTest = time.Hour
	for _, tt := range []struct {
		check Program
		every time.Duration
		want  deploykit.ContainerStatus
	}{
		{HealthyCheck, neverDuringTheTest, deploykit.ContainerStarting},
		{HealthyCheck, time.Second, deploykit.ContainerHealthy},
		{FailingCheck, time.Second, deploykit.ContainerUnhealthy},
	} {
		app := newApp(t, engine, StaysUp)
		app.Containers[0].HealthCheck = &deploykit.TemplateHealthCheck{Test: []string{"CMD-SHELL", string(tt.check)}, Interval: tt.every, Retries: 1}
		mustStart(t, engine, app)
		if c := mustFind(t, engine, app); tt.every == neverDuringTheTest && c.Status != tt.want {
			t.Errorf("before its first check it is %s", c.Status)
		}
		mustBecome(t, engine, app, tt.want)
		deleteApp(t, engine, app)
	}
}

func takenPortIsRefused(t *testing.T, engine deploykit.ContainerEngine) {
	port := holdPort(t)
	first, second := newApp(t, engine, StaysUp), newApp(t, engine, StaysUp)
	for _, app := range []*deploykit.AppSpec{first, second} {
		app.Ports = []deploykit.PortSpec{{Container: "web", Port: 80, Protocol: deploykit.ProtocolTCP, HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: port}}
	}
	c := mustStart(t, engine, first)
	if held := mustFind(t, engine, first).Ports; len(held) != 1 || held[0].HostPort != port || held[0].Protocol != deploykit.ProtocolTCP {
		t.Errorf("ports=%+v", held)
	}
	waiting := mustCreate(t, engine, second)
	mustRefuse(t, engine.StartContainer(t.Context(), waiting), deploykit.ProblemPortTaken)
	mustStop(t, engine, c)
	if err := engine.StartContainer(t.Context(), waiting); err != nil {
		t.Errorf("the port is free again: %v", err)
	}
}

func knowsVolumesItWrites(t *testing.T, engine deploykit.ContainerEngine) {
	app := newApp(t, engine, StaysUp)
	app.Containers[0].Mounts = []deploykit.TemplateMount{{Volume: "data", Path: "/data"}, {Volume: "seen", Path: "/seen", ReadOnly: true}}
	mustCreate(t, engine, app)
	if c := mustFind(t, engine, app); !slices.Equal(c.Volumes, []string{"data"}) {
		t.Errorf("volumes=%q", c.Volumes)
	}
}

func usedNetworkAndVolumesAreKept(t *testing.T, engine deploykit.ContainerEngine) {
	app := newApp(t, engine, StaysUp)
	app.Containers[0].Mounts = []deploykit.TemplateMount{{Volume: "data", Path: "/data"}}
	c := mustStart(t, engine, app)
	mustRefuse(t, engine.DeleteNetworkAndFiles(t.Context(), app.AppID), deploykit.ProblemRefused)
	mustRefuse(t, engine.DeleteVolumes(t.Context(), app.AppID), deploykit.ProblemRefused)
	mustDelete(t, engine, c)
	for range 2 {
		if err := errors.Join(engine.DeleteNetworkAndFiles(t.Context(), app.AppID), engine.DeleteVolumes(t.Context(), app.AppID)); err != nil {
			t.Error(err)
		}
	}
}

func findsOnlyItsApp(t *testing.T, engine deploykit.ContainerEngine) {
	mine, other := newApp(t, engine, StaysUp), newApp(t, engine, StaysUp)
	c := mustCreate(t, engine, mine)
	mustCreate(t, engine, other)
	if found := mustFind(t, engine, mine); found.ID != c.ID || found.AppID != mine.AppID || found.DeploymentID != mine.DeploymentID || found.Name != "web" {
		t.Errorf("found=%+v", found)
	}
	if found, err := engine.FindContainers(t.Context(), deploykit.AppID{}); err != nil || len(found) > 0 {
		t.Errorf("found=%v err=%v", found, err)
	}
}

func changesAreTold(t *testing.T, engine deploykit.ContainerEngine) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	herald, app := newApp(t, engine, StaysUp), newApp(t, engine, StaysUp)
	heralded, told := make(chan struct{}, 1), make(chan struct{}, 1)
	go engine.WatchContainers(ctx, func(id deploykit.AppID) {
		var word chan struct{}
		switch id {
		case herald.AppID:
			word = heralded
		case app.AppID:
			word = told
		}
		select {
		case word <- struct{}{}:
		default:
		}
	})
	hasWord := func(word chan struct{}) bool {
		select {
		case <-word:
			return true
		default:
			return false
		}
	}
	waitFor(t, "watch that has begun", func() bool {
		mustStop(t, engine, mustStart(t, engine, herald))
		return hasWord(heralded)
	})

	app.Containers[0].HealthCheck = &deploykit.TemplateHealthCheck{Test: []string{"CMD-SHELL", string(HealthyCheck)}, Interval: time.Second}
	var c *deploykit.Container
	var seenWhenTold []*deploykit.Container
	is := func(want func(deploykit.ContainerStatus) bool) func() bool {
		return func() bool { return len(seenWhenTold) == 1 && want(seenWhenTold[0].Status) }
	}
	for _, change := range []struct {
		name string
		do   func()
		told func() bool
	}{
		{"start", func() { c = mustStart(t, engine, app) }, is(deploykit.ContainerStatus.Up)},
		{"health", func() {}, is(func(s deploykit.ContainerStatus) bool { return s == deploykit.ContainerHealthy })},
		{"stop", func() { mustStop(t, engine, c) }, is(func(s deploykit.ContainerStatus) bool { return s == deploykit.ContainerExited })},
		{"delete", func() { mustDelete(t, engine, c) }, func() bool { return len(seenWhenTold) == 0 }},
	} {
		change.do()
		waitFor(t, "word of its "+change.name, func() bool {
			if hasWord(told) {
				seenWhenTold = mustFindAll(t, engine, app)
			}
			return change.told()
		})
	}
}

var ids deploykit.IDGenerator

func newApp(tb testing.TB, engine deploykit.ContainerEngine, program Program) *deploykit.AppSpec {
	tb.Helper()
	app := &deploykit.AppSpec{
		AppID: deploykit.NewID[deploykit.App](&ids, time.Now()), DeploymentID: deploykit.NewID[deploykit.Deployment](&ids, time.Now()), Want: deploykit.WantRunning,
		Containers: []deploykit.TemplateContainer{{Name: "web", Image: Image, Command: []string{"sh", "-c", string(program)}}},
	}
	tb.Cleanup(func() { deleteApp(tb, engine, app) })
	return app
}

func deleteApp(tb testing.TB, engine deploykit.ContainerEngine, app *deploykit.AppSpec) {
	tb.Helper()
	ctx := context.Background()
	found, err := engine.FindContainers(ctx, app.AppID)
	for _, c := range found {
		err = errors.Join(err, engine.DeleteContainer(ctx, c))
	}
	if err := errors.Join(err, engine.DeleteNetworkAndFiles(ctx, app.AppID), engine.DeleteVolumes(ctx, app.AppID)); err != nil {
		tb.Error(err)
	}
}

func ProgramOf(command []string) Program { return Program(command[len(command)-1]) }

func mustCreate(tb testing.TB, engine deploykit.ContainerEngine, app *deploykit.AppSpec) *deploykit.Container {
	tb.Helper()
	c, err := engine.CreateContainer(tb.Context(), app, "web")
	if err != nil {
		tb.Fatal(err)
	}
	return c
}

func mustStart(tb testing.TB, engine deploykit.ContainerEngine, app *deploykit.AppSpec) *deploykit.Container {
	tb.Helper()
	c := mustCreate(tb, engine, app)
	if err := engine.StartContainer(tb.Context(), c); err != nil {
		tb.Fatal(err)
	}
	return c
}

func mustStop(tb testing.TB, engine deploykit.ContainerEngine, c *deploykit.Container) {
	tb.Helper()
	if err := engine.StopContainer(tb.Context(), c, 0); err != nil {
		tb.Fatal(err)
	}
}

func mustDelete(tb testing.TB, engine deploykit.ContainerEngine, c *deploykit.Container) {
	tb.Helper()
	if err := engine.DeleteContainer(tb.Context(), c); err != nil {
		tb.Fatal(err)
	}
}

func mustFindAll(tb testing.TB, engine deploykit.ContainerEngine, app *deploykit.AppSpec) []*deploykit.Container {
	tb.Helper()
	found, err := engine.FindContainers(tb.Context(), app.AppID)
	if err != nil {
		tb.Fatal(err)
	}
	return found
}

func mustFind(tb testing.TB, engine deploykit.ContainerEngine, app *deploykit.AppSpec) *deploykit.Container {
	tb.Helper()
	found := mustFindAll(tb, engine, app)
	if len(found) != 1 {
		tb.Fatalf("found %d containers", len(found))
	}
	return found[0]
}

func mustBecome(tb testing.TB, engine deploykit.ContainerEngine, app *deploykit.AppSpec, want deploykit.ContainerStatus) *deploykit.Container {
	tb.Helper()
	var c *deploykit.Container
	waitFor(tb, string(want), func() bool {
		c = mustFind(tb, engine, app)
		return c.Status == want
	})
	return c
}

func mustRefuse(tb testing.TB, err error, code deploykit.AppProblemCode) {
	tb.Helper()
	var p *deploykit.AppProblem
	if !errors.As(err, &p) || p.Code != code {
		tb.Fatalf("err=%v, want %s", err, code)
	}
}

const hung = 5 * time.Minute

func waitFor(tb testing.TB, what string, done func() bool) {
	tb.Helper()
	for deadline := time.Now().Add(hung); !done(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			tb.Fatalf("no %s after %s", what, hung)
		}
	}
}
