package deploykit_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deploykitdev/deploykit"
)

type fakeEngine struct {
	mu             sync.Mutex
	containers     []*fakeContainer
	log            []string
	refusals       map[string]error
	statuses       map[string]deploykit.ContainerStatus
	exitCodes      map[string]int
	made           int
	changed        func(deploykit.AppID)
	records        map[deploykit.AppID][]byte
	specs          map[deploykit.AppID][]byte
	downIn         int
	down           bool
	wentDown       chan struct{}
	eventsLost     chan struct{}
	begun          map[string]bool
	brokenRules    []string
	recordsRefused bool
	specsRefused   bool
}

var errDown = errors.New("connection refused")

type fakeContainer struct {
	deploykit.Container
	spec deploykit.TemplateContainer
	said []*deploykit.LogLine
}

var _ deploykit.ContainerEngine = (*fakeEngine)(nil)

func newFakeEngine() *fakeEngine {
	return &fakeEngine{
		refusals: map[string]error{}, statuses: map[string]deploykit.ContainerStatus{}, exitCodes: map[string]int{},
		records: map[deploykit.AppID][]byte{}, specs: map[deploykit.AppID][]byte{},
		wentDown: make(chan struct{}, 1), eventsLost: make(chan struct{}), begun: map[string]bool{},
	}
}

func (e *fakeEngine) do(action string) error {
	if e.down {
		return errDown
	}
	if err := e.refusals[action]; err != nil {
		return err
	}
	e.log = append(e.log, action)
	e.countDown()
	return nil
}

func (e *fakeEngine) countDown() {
	if e.downIn == 0 {
		return
	}
	if e.downIn--; e.downIn == 0 {
		e.down = true
		e.wentDown <- struct{}{}
	}
}

func (e *fakeEngine) LoadAppRecord(id deploykit.AppID) (*deploykit.AppRecord, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.records[id] == nil {
		return nil, nil
	}
	var record deploykit.AppRecord
	return &record, json.Unmarshal(e.records[id], &record)
}

func (e *fakeEngine) SaveAppRecord(id deploykit.AppID, record *deploykit.AppRecord) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.down {
		return errDown
	}
	if e.recordsRefused {
		return syscall.ENOSPC
	}
	b, err := json.Marshal(record)
	e.records[id] = b
	e.countDown()
	return err
}

func (e *fakeEngine) savedRecord(id deploykit.AppID) deploykit.AppRecord {
	var record deploykit.AppRecord
	if b := e.records[id]; b != nil {
		if err := json.Unmarshal(b, &record); err != nil {
			panic(err)
		}
	}
	return record
}

func (e *fakeEngine) DeleteAppRecord(id deploykit.AppID) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.down {
		return errDown
	}
	delete(e.records, id)
	return nil
}

func (e *fakeEngine) FindSavedApps() ([]deploykit.AppID, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Collect(maps.Keys(e.specs)), nil
}

func (e *fakeEngine) LoadAppSpec(id deploykit.AppID) (*deploykit.AppSpec, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var spec deploykit.AppSpec
	return &spec, json.Unmarshal(e.specs[id], &spec)
}

func (e *fakeEngine) SaveAppSpec(spec *deploykit.AppSpec) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.specsRefused {
		return syscall.ENOSPC
	}
	b, err := json.Marshal(spec)
	e.specs[spec.AppID] = b
	return err
}

func (e *fakeEngine) DeleteAppSpec(id deploykit.AppID) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.specs, id)
	return nil
}

func (e *fakeEngine) goDown() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.down = true
}

func (e *fakeEngine) goDownAfter(actions int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.downIn = actions
}

func (e *fakeEngine) refuseRecords(full bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.recordsRefused = full
}

func (e *fakeEngine) refuseSpecs(refused bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.specsRefused = refused
}

func (e *fakeEngine) prune() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.containers = slices.DeleteFunc(e.containers, func(c *fakeContainer) bool { return !c.Status.Up() })
}

func (e *fakeEngine) stopEverything() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, c := range e.containers {
		if c.Status.Up() {
			c.Status = deploykit.ContainerExited
		}
	}
}

func (e *fakeEngine) recover() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.down, e.downIn = false, 0
}

func (e *fakeEngine) FindContainers(_ context.Context, id deploykit.AppID) ([]*deploykit.Container, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.down {
		return nil, errDown
	}
	var found []*deploykit.Container
	for _, c := range e.containers {
		if c.AppID == id {
			copied := c.Container
			found = append(found, &copied)
		}
	}
	return found, nil
}

func (e *fakeEngine) WatchContainers(ctx context.Context, changed func(deploykit.AppID)) error {
	e.mu.Lock()
	e.changed = changed
	e.mu.Unlock()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-e.eventsLost:
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.changed = func(deploykit.AppID) {}
	return io.ErrUnexpectedEOF
}

func (e *fakeEngine) PullImage(_ context.Context, image string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if slices.Contains(e.log, "pull "+image) {
		return nil
	}
	return e.do("pull " + image)
}

func (e *fakeEngine) CreateContainer(_ context.Context, app *deploykit.AppSpec, name string) (*deploykit.Container, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.do("create " + name); err != nil {
		return nil, err
	}
	if saved := e.savedRecord(app.AppID); saved.Attempt == app.DeploymentID && saved.Problem != nil {
		e.brokenRules = append(e.brokenRules, name+" of a failed deployment was made again")
	}
	e.made++
	spec := app.Container(name)
	c := &fakeContainer{
		Container: deploykit.Container{
			ID: fmt.Sprint(e.made), AppID: app.AppID, DeploymentID: app.DeploymentID, Name: name, Hash: app.ContainerHash(spec),
			Ports: app.PortsOf(name), Volumes: writtenBy(spec), Status: deploykit.ContainerCreated, CreatedAt: time.Now(),
		},
		spec: *spec,
	}
	e.containers = append(e.containers, c)
	copied := c.Container
	return &copied, nil
}

func writtenBy(spec *deploykit.TemplateContainer) []string {
	var volumes []string
	for _, m := range spec.Mounts {
		if m.Volume != "" && !m.ReadOnly {
			volumes = append(volumes, m.Volume)
		}
	}
	return volumes
}

func (e *fakeEngine) StartContainer(_ context.Context, c *deploykit.Container) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !slices.ContainsFunc(e.containers, func(x *fakeContainer) bool { return x.ID == c.ID }) {
		return &deploykit.AppProblem{Code: deploykit.ProblemContainerGone}
	}
	x := e.find(c)
	if x.Status.Up() {
		return nil
	}
	if err := e.do("start " + c.Name); err != nil {
		return err
	}
	for _, other := range e.containers {
		if other != x && other.AppID == x.AppID && other.Name == x.Name && other.Status.Up() && slices.ContainsFunc(x.Volumes, func(v string) bool { return slices.Contains(other.Volumes, v) }) {
			panic("two containers of " + x.Name + " run on one volume")
		}
		if other != x && other.Status.Up() && slices.ContainsFunc(other.Ports, func(p deploykit.PortSpec) bool {
			return slices.ContainsFunc(x.Ports, func(q deploykit.PortSpec) bool { return p.HostPort == q.HostPort })
		}) {
			return &deploykit.AppProblem{Code: deploykit.ProblemPortTaken}
		}
	}
	if x.spec.RunOnce {
		if e.begun[x.Hash] {
			e.brokenRules = append(e.brokenRules, x.Name+" ran twice for one deployment")
		}
		e.begun[x.Hash] = true
	}
	x.StartedAt = time.Now()
	switch status := e.statuses[x.Name+" "+x.spec.Image]; {
	case x.spec.RunOnce && status == "":
		code := e.exitCodes[x.Name]
		x.Status, x.ExitCode = deploykit.ContainerExited, &code
	case status != "":
		x.Status = status
	case x.spec.HealthCheck != nil:
		x.Status = deploykit.ContainerHealthy
	default:
		x.Status = deploykit.ContainerRunning
	}
	return nil
}

func (e *fakeEngine) StopContainer(_ context.Context, c *deploykit.Container, _ time.Duration) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.do("stop " + c.Name); err != nil {
		return err
	}
	e.find(c).Status = deploykit.ContainerExited
	return nil
}

func (e *fakeEngine) DeleteContainer(_ context.Context, c *deploykit.Container) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.do("delete " + c.Name); err != nil {
		return err
	}
	if e.savedRecord(c.AppID).Good[c.Name] == c.Hash {
		e.brokenRules = append(e.brokenRules, c.Name+" of the last good version on record was deleted")
	}
	e.containers = slices.DeleteFunc(e.containers, func(x *fakeContainer) bool { return x.ID == c.ID })
	return nil
}

func (e *fakeEngine) DeleteNetworkAndFiles(context.Context, deploykit.AppID) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.do("delete network")
}

func (e *fakeEngine) DeleteVolumes(context.Context, deploykit.AppID) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.do("delete volumes")
}

func (e *fakeEngine) ReadLogs(ctx context.Context, c *deploykit.Container, filter deploykit.LogFilter, each func(*deploykit.LogLine) error) error {
	for tail := filter.Tail; ; tail = 0 {
		lines, up := e.linesAfter(c, filter.After)
		if tail > 0 {
			lines = lines[max(0, len(lines)-tail):]
		}
		for _, line := range lines {
			if err := each(line); err != nil {
				return err
			}
			filter.After = line.Time
		}
		if !filter.Follow || !up {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (e *fakeEngine) linesAfter(c *deploykit.Container, after time.Time) (lines []*deploykit.LogLine, up bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, x := range e.containers {
		if x.ID == c.ID {
			isOld := func(line *deploykit.LogLine) bool { return !line.Time.After(after) }
			return slices.DeleteFunc(slices.Clone(x.said), isOld), x.Status.Up()
		}
	}
	return nil, false
}

func (e *fakeEngine) mustStart(tb testing.TB, app *deploykit.AppSpec, name string) {
	tb.Helper()
	c, err := e.CreateContainer(tb.Context(), app, name)
	if err == nil {
		err = e.StartContainer(tb.Context(), c)
	}
	if err != nil {
		tb.Fatal(err)
	}
}

func (e *fakeEngine) say(name string, texts ...string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, c := range e.containers {
		if c.Name != name || !c.Status.Up() {
			continue
		}
		for i, text := range texts {
			c.said = append(c.said, &deploykit.LogLine{Time: time.Now().Add(time.Duration(i)), Container: name, Text: text})
		}
	}
}

func (e *fakeEngine) find(c *deploykit.Container) *fakeContainer {
	i := slices.IndexFunc(e.containers, func(x *fakeContainer) bool { return x.ID == c.ID })
	if i < 0 {
		panic("no container " + c.Name)
	}
	return e.containers[i]
}

func (e *fakeEngine) behave(name, image string, status deploykit.ContainerStatus) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.statuses[name+" "+image] = status
}

func (e *fakeEngine) exitWith(name string, code int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.exitCodes[name] = code
}

func (e *fakeEngine) refuse(action string, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.refusals[action] = err
}

func (e *fakeEngine) become(name string, status deploykit.ContainerStatus) {
	e.mu.Lock()
	var id deploykit.AppID
	for _, c := range e.containers {
		if c.Name == name && c.Status.Up() {
			c.Status, id = status, c.AppID
		}
	}
	changed := e.changed
	e.mu.Unlock()
	changed(id)
}

func (e *fakeEngine) restartOnce(name string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, c := range e.containers {
		if c.Name == name && c.Status.Up() {
			c.Restarts, c.StartedAt = 1, time.Now()
		}
	}
}

func (e *fakeEngine) startByHand(name, image string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, c := range e.containers {
		if c.Name == name && c.spec.Image == image {
			c.Status = deploykit.ContainerRunning
		}
	}
}

func (e *fakeEngine) finishRunOnce(name string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, c := range e.containers {
		if c.Name == name && c.Status.Up() {
			c.Status, c.ExitCode = deploykit.ContainerExited, new(0)
		}
	}
}

func (e *fakeEngine) lose(name string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.containers = slices.DeleteFunc(e.containers, func(c *fakeContainer) bool { return c.Name == name })
}

func (e *fakeEngine) has(name, image string) bool {
	synctest.Wait()
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.ContainsFunc(e.containers, func(c *fakeContainer) bool { return c.Name == name && c.spec.Image == image })
}

func (e *fakeEngine) imageOf(name string) string {
	synctest.Wait()
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, c := range e.containers {
		if c.Name == name && c.Status.Up() {
			return c.spec.Image
		}
	}
	return "none"
}

func (e *fakeEngine) runs(name string) bool {
	synctest.Wait()
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.ContainsFunc(e.containers, func(c *fakeContainer) bool { return c.Name == name && c.Status.Up() })
}

func (e *fakeEngine) mustRun(tb testing.TB, want ...string) {
	tb.Helper()
	synctest.Wait()
	e.mu.Lock()
	defer e.mu.Unlock()
	var got []string
	for _, c := range e.containers {
		if c.Status.Up() {
			got = append(got, c.Name+" "+c.spec.Image)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		tb.Errorf("running=%q, want %q", got, want)
	}
}

func (e *fakeEngine) mustHaveKeptTheRules(tb testing.TB) {
	tb.Helper()
	synctest.Wait()
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, rule := range e.brokenRules {
		tb.Error(rule)
	}
}

func (e *fakeEngine) clearLog() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.log = nil
}

func (e *fakeEngine) logged() []string {
	synctest.Wait()
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.log)
}

func (e *fakeEngine) mustHaveLogged(tb testing.TB, want ...string) {
	tb.Helper()
	got := e.logged()
	sortRuns(got)
	if !slices.Equal(got, want) {
		tb.Errorf("logged=\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func sortRuns(actions []string) {
	verb := func(s string) string { return strings.SplitN(s, " ", 2)[0] }
	for i := 0; i < len(actions); {
		j := i + 1
		for j < len(actions) && verb(actions[j]) == verb(actions[i]) && verb(actions[i]) != "create" && actions[j] != "delete network" && actions[j] != "delete volumes" {
			j++
		}
		slices.Sort(actions[i:j])
		i = j
	}
}
