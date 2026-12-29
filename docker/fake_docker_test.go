package docker

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/deploykitdev/deploykit"
)

type memoryListener struct {
	conns  chan net.Conn
	closed context.Context
	close  context.CancelFunc
}

func newMemoryListener() *memoryListener {
	l := &memoryListener{conns: make(chan net.Conn)}
	l.closed, l.close = context.WithCancel(context.Background())
	return l
}

func (l *memoryListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.closed.Done():
		return nil, net.ErrClosed
	}
}

func (l *memoryListener) Dial(ctx context.Context, _, _ string) (net.Conn, error) {
	ours, theirs := net.Pipe()
	select {
	case l.conns <- theirs:
		return ours, nil
	case <-l.closed.Done():
		return nil, net.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (l *memoryListener) Close() error {
	l.close()
	return nil
}

func (l *memoryListener) Addr() net.Addr { return &net.UnixAddr{Name: "docker", Net: "memory"} }

type fakeDocker struct {
	*Engine
	apiVersion atomic.Value
}

func (d *fakeDocker) upgradeTo(apiVersion string) { d.apiVersion.Store(apiVersion) }

func newFakeDocker(t *testing.T, routes map[string]http.HandlerFunc) *fakeDocker {
	t.Helper()
	fake := &fakeDocker{}
	fake.upgradeTo("1.47")
	mux := http.NewServeMux()
	mux.HandleFunc("/_ping", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Api-Version", fake.apiVersion.Load().(string))
	})
	for route, handle := range routes {
		method, path, _ := strings.Cut(route, " ")
		mux.HandleFunc(method+" /v1.47"+path, handle)
	}
	listener, server := newMemoryListener(), &http.Server{Handler: mux}
	go server.Serve(listener)
	t.Cleanup(func() { server.Close() })

	const host = "tcp://docker"
	fake.Engine = NewEngine(host, t.TempDir())
	var err error
	if fake.docker, err = client.New(client.WithHost(host), client.WithDialContext(listener.Dial)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { fake.Close() })
	return fake
}

func answers(status int, body any) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(body)
	}
}

func refuses(status int, message string) http.HandlerFunc {
	return answers(status, map[string]string{"message": message})
}

var ids deploykit.IDGenerator

func newContainerOf(app deploykit.AppID, id string) container.InspectResponse {
	return container.InspectResponse{
		ID:    id,
		State: &container.State{Status: container.StateRunning},
		Config: &container.Config{Labels: map[string]string{
			labelApp:        app.String(),
			labelDeployment: deploykit.NewID[deploykit.Deployment](&ids, time.Now()).String(),
			labelContainer:  "web",
		}},
	}
}

func mustRefuse(tb testing.TB, err error, code deploykit.AppProblemCode, detail string) {
	tb.Helper()
	var p *deploykit.AppProblem
	if !errors.As(err, &p) || p.Code != code || !strings.Contains(p.Detail, detail) {
		tb.Fatalf("err=%v, want %s with %q", err, code, detail)
	}
}

func TestEngine_FindContainers_FewAppsAtOnce(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const apps = 40
		var asking atomic.Int64
		answer := make(chan struct{})
		engine := newFakeDocker(t, map[string]http.HandlerFunc{
			"GET /containers/json": func(w http.ResponseWriter, r *http.Request) {
				asking.Add(1)
				<-answer
				asking.Add(-1)
				answers(http.StatusOK, []container.Summary{})(w, r)
			},
		})
		var looks sync.WaitGroup
		for range apps {
			looks.Go(func() {
				if _, err := engine.FindContainers(t.Context(), deploykit.NewID[deploykit.App](&ids, time.Now())); err != nil {
					t.Error(err)
				}
			})
		}
		for answered := range int64(apps) {
			synctest.Wait()
			if n, want := asking.Load(), min(4, apps-answered); n != want {
				t.Errorf("Docker is asked for %d apps at once after %d answers, want %d", n, answered, want)
			}
			answer <- struct{}{}
		}
		looks.Wait()
	})
}

func TestEngine_FindContainers_DeletedMeanwhile(t *testing.T) {
	t.Parallel()
	app := deploykit.NewID[deploykit.App](&ids, time.Now())
	const goneMessage = "No such container: old"
	for _, tt := range []struct {
		name  string
		lists [][]container.Summary
		want  string
	}{
		{"ReplacementIsFound", [][]container.Summary{{{ID: "old"}}, {{ID: "new"}}}, "new"},
		{"StillListedIsBelievedGone", [][]container.Summary{{{ID: "old"}, {ID: "new"}}, {{ID: "old"}, {ID: "new"}}}, "new"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				looks := 0
				engine := newFakeDocker(t, map[string]http.HandlerFunc{
					"GET /containers/json": func(w http.ResponseWriter, r *http.Request) {
						answers(http.StatusOK, tt.lists[min(looks, len(tt.lists)-1)])(w, r)
						looks++
					},
					"GET /containers/old/json": refuses(http.StatusNotFound, goneMessage),
					"GET /containers/new/json": answers(http.StatusOK, newContainerOf(app, "new")),
				})
				found, err := engine.FindContainers(t.Context(), app)
				if err != nil || len(found) != 1 || found[0].ID != tt.want || looks != len(tt.lists) {
					t.Errorf("found=%v err=%v after %d looks, want %s after %d", found, err, looks, tt.want, len(tt.lists))
				}
			})
		})
	}
}

func TestEngine_StartContainer_NetworkGone(t *testing.T) {
	t.Parallel()
	const (
		full         = "all predefined address pools have been fully subnetted"
		wrongSize    = "invalid address pool"
		fullBefore27 = "could not find an available, non-overlapping IPv4 address pool among the defaults to assign to the network"
		dockersPick  = ""
		smallOne     = "0.0.0.0/24"
	)
	made := answers(http.StatusCreated, network.CreateResponse{ID: "made"})
	for _, tt := range []struct {
		name          string
		upgradedTo    string
		answers       map[string]http.HandlerFunc
		wantsAskedFor []string
		wantsProblem  deploykit.AppProblemCode
	}{
		{"BeforeDocker29", "1.51", map[string]http.HandlerFunc{dockersPick: made}, []string{dockersPick}, ""},
		{"BeforeDocker29_ErrFull", "1.51", map[string]http.HandlerFunc{dockersPick: refuses(http.StatusBadRequest, full)}, []string{dockersPick}, deploykit.ProblemNoNetworkLeft},
		{"BeforeDocker27_ErrFull", "1.45", map[string]http.HandlerFunc{dockersPick: refuses(http.StatusNotFound, fullBefore27)}, []string{dockersPick}, deploykit.ProblemNoNetworkLeft},
		{"Docker29", "1.52", map[string]http.HandlerFunc{smallOne: made}, []string{smallOne}, ""},
		{"Docker29_ErrFull", "1.52", map[string]http.HandlerFunc{smallOne: refuses(http.StatusBadRequest, full), dockersPick: refuses(http.StatusBadRequest, full)}, []string{smallOne, dockersPick}, deploykit.ProblemNoNetworkLeft},
		{"Docker29_SmallerPools", "1.52", map[string]http.HandlerFunc{smallOne: refuses(http.StatusBadRequest, wrongSize), dockersPick: made}, []string{smallOne, dockersPick}, ""},
		{"Docker29_ErrOther", "1.52", map[string]http.HandlerFunc{smallOne: refuses(http.StatusInternalServerError, "boom")}, []string{smallOne}, deploykit.ProblemRefused},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				app := deploykit.NewID[deploykit.App](&ids, time.Now())
				var askedFor []string
				connected := false
				engine := newFakeDocker(t, map[string]http.HandlerFunc{
					"POST /containers/web/start": func(w http.ResponseWriter, r *http.Request) {
						if connected {
							w.WriteHeader(http.StatusNoContent)
							return
						}
						refuses(http.StatusNotFound, "failed to set up container networking: network "+app.String()+" not found")(w, r)
					},
					"GET /containers/web/json":            answers(http.StatusOK, newContainerOf(app, "web")),
					"GET /networks/{network}":             refuses(http.StatusNotFound, "network "+app.String()+" not found"),
					"POST /networks/{network}/disconnect": answers(http.StatusOK, nil),
					"POST /networks/{network}/connect": func(http.ResponseWriter, *http.Request) {
						connected = true
					},
					"POST /networks/create": func(w http.ResponseWriter, r *http.Request) {
						var req network.CreateRequest
						if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
							t.Error(err)
						}
						subnet := dockersPick
						if req.IPAM != nil {
							subnet = req.IPAM.Config[0].Subnet.String()
						}
						if req.Name != app.String() || req.Labels[labelApp] != app.String() {
							t.Errorf("request=%+v", req)
						}
						askedFor = append(askedFor, subnet)
						tt.answers[subnet](w, r)
					},
				})
				if err := engine.Ping(t.Context()); err != nil {
					t.Fatal(err)
				}
				engine.upgradeTo(tt.upgradedTo)
				err := engine.StartContainer(t.Context(), &deploykit.Container{ID: "web", AppID: app, Name: "web"})
				if tt.wantsProblem != "" {
					mustRefuse(t, err, tt.wantsProblem, "")
				} else if err != nil || !connected {
					t.Errorf("err=%v connected=%t", err, connected)
				}
				if !slices.Equal(askedFor, tt.wantsAskedFor) {
					t.Errorf("asked for %q, want %q", askedFor, tt.wantsAskedFor)
				}
			})
		})
	}
}

func TestEngine_FinishesWhatDockerWasAskedFor(t *testing.T) {
	t.Parallel()
	app := newFakeApp(deploykit.TemplateContainer{Name: "web", Image: "app:1"})
	web := &deploykit.Container{ID: "web", AppID: app.AppID, Name: "web"}
	for _, tt := range []struct {
		name   string
		route  string
		answer http.HandlerFunc
		change func(ctx context.Context, engine *fakeDocker) error
	}{
		{"Create", "POST /containers/create", answers(http.StatusCreated, container.CreateResponse{ID: "web"}), func(ctx context.Context, engine *fakeDocker) error {
			_, err := engine.CreateContainer(ctx, app, "web")
			return err
		}},
		{"Start", "POST /containers/web/start", answers(http.StatusNoContent, nil), func(ctx context.Context, engine *fakeDocker) error {
			return engine.StartContainer(ctx, web)
		}},
		{"Stop", "POST /containers/web/stop", answers(http.StatusNoContent, nil), func(ctx context.Context, engine *fakeDocker) error {
			return engine.StopContainer(ctx, web, time.Second)
		}},
		{"Delete", "DELETE /containers/web", answers(http.StatusNoContent, nil), func(ctx context.Context, engine *fakeDocker) error {
			return engine.DeleteContainer(ctx, web)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ctx, interrupt := context.WithCancel(t.Context())
				defer interrupt()
				engine := newFakeDocker(t, map[string]http.HandlerFunc{
					"GET /networks/{network}":  answers(http.StatusOK, network.Inspect{}),
					"GET /containers/web/json": answers(http.StatusOK, newContainerOf(app.AppID, "web")),
					tt.route: func(w http.ResponseWriter, r *http.Request) {
						interrupt()
						synctest.Wait()
						tt.answer(w, r)
					},
				})
				if err := tt.change(ctx, engine); err != nil || ctx.Err() == nil {
					t.Errorf("err=%v, interrupted: %v", err, ctx.Err())
				}
			})
		})
	}
}

func newFakeApp(c deploykit.TemplateContainer) *deploykit.AppSpec {
	return &deploykit.AppSpec{
		AppID:        deploykit.NewID[deploykit.App](&ids, time.Now()),
		DeploymentID: deploykit.NewID[deploykit.Deployment](&ids, time.Now()),
		Containers:   []deploykit.TemplateContainer{c},
	}
}

func TestEngine_CreateContainer_AsksForAllTheEntrySays(t *testing.T) {
	t.Parallel()
	app := newFakeApp(deploykit.TemplateContainer{
		Name:        "web",
		About:       "The shop",
		Kind:        deploykit.KindPostgres,
		MemoryLimit: 1 << 30,
		Image:       "shop:1",
		Entrypoint:  []string{"/shop"},
		Command:     []string{"serve"},
		Environment: []deploykit.TemplateEnv{{Name: "PRICE", Value: new("$5")}, {Name: "UNSET"}},
		Mounts:      []deploykit.TemplateMount{{Volume: "data", Path: "/data"}, {Volume: "assets", Path: "/assets", ReadOnly: true}},
		DependsOn:   []deploykit.TemplateDependency{{Container: "database", Condition: deploykit.DependencyHealthy}},
		HealthCheck: &deploykit.TemplateHealthCheck{Test: []string{"CMD", "true"}, Interval: time.Second, Timeout: 2 * time.Second, StartPeriod: 3 * time.Second, Retries: 4},
		RunOnce:     true,
		ShmSize:     1 << 20,
	})
	app.Ports = []deploykit.PortSpec{{Container: "web", Port: 80, Protocol: deploykit.ProtocolTCP, HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: 8080}}
	web := app.Containers[0]
	for _, said := range []any{web, *web.HealthCheck, app.Ports[0]} {
		for field, value := range reflect.ValueOf(said).Fields() {
			if value.IsZero() {
				t.Errorf("%T says nothing about %s, so nobody knows whether Docker hears it", said, field.Name)
			}
		}
	}

	volume := func(name string) string { return app.AppID.String() + "-" + name }
	port := network.MustParsePort("80/tcp")
	want := container.CreateRequest{
		Config: &container.Config{
			Image:        "shop:1",
			Entrypoint:   []string{"/shop"},
			Cmd:          []string{"serve"},
			Env:          []string{"PRICE=$5"},
			ExposedPorts: network.PortSet{port: {}},
			Healthcheck:  &container.HealthConfig{Test: []string{"CMD", "true"}, Interval: time.Second, Timeout: 2 * time.Second, StartPeriod: 3 * time.Second, Retries: 4},
			Labels: map[string]string{
				"deploykit.dev/app":        app.AppID.String(),
				"deploykit.dev/deployment": app.DeploymentID.String(),
				"deploykit.dev/container":  "web",
				"deploykit.dev/hash":       app.ContainerHash(&web),
			},
		},
		HostConfig: &container.HostConfig{
			NetworkMode:   container.NetworkMode(app.AppID.String()),
			PortBindings:  network.PortMap{port: {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: "8080"}}},
			RestartPolicy: container.RestartPolicy{Name: "no"},
			LogConfig:     container.LogConfig{Type: "local", Config: map[string]string{"max-size": "10m", "max-file": "3"}},
			ShmSize:       1 << 20,
			Resources:     container.Resources{Memory: 1 << 30},
			Mounts: []mount.Mount{
				{Type: mount.TypeVolume, Source: volume("data"), Target: "/data"},
				{Type: mount.TypeVolume, Source: volume("assets"), Target: "/assets", ReadOnly: true},
			},
		},
		NetworkingConfig: &network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{app.AppID.String(): {Aliases: []string{"web"}}}},
	}
	synctest.Test(t, func(t *testing.T) {
		var got container.CreateRequest
		engine := newFakeDocker(t, map[string]http.HandlerFunc{
			"GET /networks/{network}": answers(http.StatusOK, network.Inspect{}),
			"POST /volumes/create":    answers(http.StatusCreated, nil),
			"POST /containers/create": func(w http.ResponseWriter, r *http.Request) {
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Error(err)
				}
				answers(http.StatusCreated, container.CreateResponse{ID: "web"})(w, r)
			},
			"GET /containers/web/json": answers(http.StatusOK, newContainerOf(app.AppID, "web")),
		})
		if _, err := engine.CreateContainer(t.Context(), app, "web"); err != nil {
			t.Fatal(err)
		}
		if got, want := mustJSON(t, got), mustJSON(t, want); got != want {
			t.Errorf("Docker was asked for\n%s\nwant\n%s", got, want)
		}
	})
}

func mustJSON(tb testing.TB, v any) string {
	tb.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		tb.Fatal(err)
	}
	return string(b)
}

func TestEngine_StopContainer_GivesItTimeToEnd(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		seconds := ""
		engine := newFakeDocker(t, map[string]http.HandlerFunc{"POST /containers/web/stop": func(w http.ResponseWriter, r *http.Request) {
			seconds = r.URL.Query().Get("t")
			w.WriteHeader(http.StatusNoContent)
		}})
		if err := engine.StopContainer(t.Context(), &deploykit.Container{ID: "web"}, 30*time.Second); err != nil || seconds != "30" {
			t.Errorf("err=%v, Docker gives it %q seconds, want 30", err, seconds)
		}
	})
}

func TestEngine_DeleteContainer_DeletesItsAnonymousVolumes(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		volumesToo := ""
		engine := newFakeDocker(t, map[string]http.HandlerFunc{"DELETE /containers/web": func(w http.ResponseWriter, r *http.Request) {
			volumesToo = r.URL.Query().Get("v")
			w.WriteHeader(http.StatusNoContent)
		}})
		if err := engine.DeleteContainer(t.Context(), &deploykit.Container{ID: "web"}); err != nil || volumesToo != "1" {
			t.Errorf("err=%v v=%q, want 1", err, volumesToo)
		}
	})
}

func TestEngine_ReadLogs(t *testing.T) {
	t.Parallel()
	const dockersLongestMessage = 16 << 10
	shown := time.Date(2026, 12, 29, 9, 0, 0, 5, time.UTC)
	next := shown.Add(time.Nanosecond)
	synctest.Test(t, func(t *testing.T) {
		var asked url.Values
		engine := newFakeDocker(t, map[string]http.HandlerFunc{"GET /containers/web/logs": func(w http.ResponseWriter, r *http.Request) {
			asked = r.URL.Query()
			say := func(at time.Time, text string) {
				message := at.Format(time.RFC3339Nano) + " " + text
				header := [8]byte{byte(stdcopy.Stdout)}
				binary.BigEndian.PutUint32(header[4:], uint32(len(message)))
				w.Write(append(header[:], message...))
			}
			say(shown, "shown before\n")
			say(next, "from Windows\r\n")
			for range 9 {
				say(next, strings.Repeat("x", dockersLongestMessage))
			}
		}})
		var lines []string
		err := engine.ReadLogs(t.Context(), &deploykit.Container{ID: "web", Name: "web"}, deploykit.LogFilter{Tail: 100, After: shown}, func(line *deploykit.LogLine) error {
			lines = append(lines, line.Text)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if tail, since := asked.Get("tail"), asked.Get("since"); tail != "100" || since != fmt.Sprintf("%d.000000005", shown.Unix()) {
			t.Errorf("Docker was asked for the last %q since %q", tail, since)
		}
		most := strings.Repeat("x", maxLogLineLen)
		if want := []string{"from Windows", most, most, most[:dockersLongestMessage]}; !slices.Equal(lines, want) {
			t.Errorf("lines=%.40q, want only what is new, in pieces of at most %d", lines, maxLogLineLen)
		}
	})
}

func TestEngine_ReadLogs_OfADeletedContainer(t *testing.T) {
	t.Parallel()
	for name, answer := range map[string]http.HandlerFunc{
		"BeingDeleted": refuses(http.StatusConflict, "can not get logs from container which is dead or marked for removal"),
		"Deleted":      refuses(http.StatusNotFound, "No such container: web"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				engine := newFakeDocker(t, map[string]http.HandlerFunc{"GET /containers/web/logs": answer})
				err := engine.ReadLogs(t.Context(), &deploykit.Container{ID: "web", Name: "web"}, deploykit.LogFilter{Follow: true}, func(line *deploykit.LogLine) error {
					t.Errorf("line=%+v", line)
					return nil
				})
				if err != nil {
					t.Errorf("following an app ends when one of its containers is replaced: %v", err)
				}
			})
		})
	}
}

func sayDownloaded(w http.ResponseWriter, n int) {
	fmt.Fprintf(w, `{"id":"a","status":"Downloading","progressDetail":{"current":%d}}`+"\n", n)
	w.(http.Flusher).Flush()
}

func TestEngine_PullImage(t *testing.T) {
	t.Parallel()
	noImage := refuses(http.StatusNotFound, "No such image: app:latest")

	t.Run("SlowIsNotStalled", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var engine *fakeDocker
			engine = newFakeDocker(t, map[string]http.HandlerFunc{
				"GET /images/{image}/json": noImage,
				"POST /images/create": func(w http.ResponseWriter, _ *http.Request) {
					for i := range 30 {
						sayDownloaded(w, i)
						time.Sleep(engine.PullStall - time.Second)
					}
				},
			})
			if err := engine.PullImage(t.Context(), "app"); err != nil {
				t.Fatal(err)
			}
		})
	})

	t.Run("ErrStalled", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			engine := newFakeDocker(t, map[string]http.HandlerFunc{
				"GET /images/{image}/json": noImage,
				"POST /images/create": func(w http.ResponseWriter, r *http.Request) {
					// To keep a connection, net/http waits 50 ms for the rest of a
					// closed body, and synctest's clock can stand still meanwhile, on
					// the mutex of an unfinished read: maybeDrainBody in its transport.go.
					w.Header().Set("Connection", "close")
					for range 1000 {
						sayDownloaded(w, 7)
						select {
						case <-r.Context().Done():
							return
						case <-time.After(time.Second):
						}
					}
				},
			})
			mustRefuse(t, engine.PullImage(t.Context(), "app"), deploykit.ProblemPullFailed, "no progress for 5m0s")
		})
	})

	for _, tt := range []struct {
		name         string
		dockerSaid   string
		wantsProblem deploykit.AppProblemCode
	}{
		{"ErrImageNotFound", `failed to resolve reference "docker.io/library/busybox:0.0.0-nope": docker.io/library/busybox:0.0.0-nope: not found`, deploykit.ProblemImageNotFound},
		{"ErrImageDenied", `pull access denied for deploykit-nope/nope, repository does not exist or may require 'docker login'`, deploykit.ProblemImageDenied},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				engine := newFakeDocker(t, map[string]http.HandlerFunc{
					"GET /images/{image}/json": noImage,
					"POST /images/create":      refuses(http.StatusNotFound, tt.dockerSaid),
				})
				mustRefuse(t, engine.PullImage(t.Context(), "app"), tt.wantsProblem, tt.dockerSaid)
			})
		})
	}
}
