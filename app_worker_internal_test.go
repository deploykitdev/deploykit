package deploykit

import (
	"bytes"
	"context"
	"testing"
	"time"
)

type settledEngine struct {
	ContainerEngine
	found []*Container
	looks int
}

func (e *settledEngine) FindContainers(context.Context, AppID) ([]*Container, error) {
	e.looks++
	var found []*Container
	for _, c := range e.found {
		inspected := *c
		found = append(found, &inspected)
	}
	return found, nil
}

func settledWorker() (*appWorker, *settledEngine, *AppSpec) {
	ids := &IDGenerator{}
	spec := &AppSpec{
		AppID:        NewID[App](ids, time.Now()),
		DeploymentID: NewID[Deployment](ids, time.Now()),
		Want:         WantRunning,
		Containers: []TemplateContainer{
			{Name: "db", Image: "db:1", Mounts: []TemplateMount{{Volume: "data", Path: "/data"}}},
			{Name: "web", Image: "web:1", Mounts: []TemplateMount{{File: "files/conf", Path: "/conf", ReadOnly: true}}},
		},
		Files: []TemplateFile{{Path: "files/conf", Content: bytes.Repeat([]byte("x"), 1<<10)}},
	}
	engine := &settledEngine{}
	for i := range spec.Containers {
		c := &spec.Containers[i]
		engine.found = append(engine.found, &Container{
			ID: c.Name, AppID: spec.AppID, DeploymentID: spec.DeploymentID, Name: c.Name, Hash: spec.ContainerHash(c), Status: ContainerHealthy,
		})
	}
	w := &appWorker{r: NewReconciler(engine, nil, nil), id: spec.AppID, spec: spec, wakeups: make(chan struct{}, 1)}
	w.record = newLiveRecord(spec)
	return w, engine, spec
}

func (e *settledEngine) CreateContainer(_ context.Context, app *AppSpec, name string) (*Container, error) {
	c := &Container{ID: name, AppID: app.AppID, DeploymentID: app.DeploymentID, Name: name, Hash: app.ContainerHash(app.Container(name)), Status: ContainerHealthy}
	inspected := *c
	e.found = append(e.found, &inspected)
	return c, nil
}

func (e *settledEngine) PullImage(context.Context, string) error { return nil }

func (e *settledEngine) StartContainer(context.Context, *Container) error { return nil }

func TestAppWorker_LooksOnceAtASettledApp(t *testing.T) {
	t.Parallel()
	w, engine, spec := settledWorker()
	if state, _, err := w.step(t.Context(), spec); err != nil || state.Phase != AppRunning || engine.looks != 1 {
		t.Errorf("a settled app: %+v, %v, %d looks, want running after one", state, err, engine.looks)
	}
	engine.found, engine.looks = engine.found[:1], 0
	if state, _, err := w.step(t.Context(), spec); err != nil || state.Phase != AppRunning || engine.looks != 2 {
		t.Errorf("an app with a container missing: %+v, %v, %d looks, want running again after two", state, err, engine.looks)
	}
}

func BenchmarkAppWorker_SettledStep(b *testing.B) {
	w, engine, spec := settledWorker()
	b.ReportAllocs()
	for b.Loop() {
		if state, _, err := w.step(b.Context(), spec); err != nil || state.Phase != AppRunning {
			b.Fatalf("%+v, %v", state, err)
		}
	}
	b.ReportMetric(float64(engine.looks)/float64(b.N), "looks/op")
}
