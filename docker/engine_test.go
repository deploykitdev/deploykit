package docker_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/docker"
	"github.com/deploykitdev/deploykit/linux"
)

const busybox = "busybox:1.37"

func TestEngine(t *testing.T) {
	t.Parallel()
	engine, files := mustOpenEngine(t)

	t.Run("RunsAndDeletes", func(t *testing.T) {
		t.Parallel()
		app := newApp(t, engine, "cat /etc/greeting; echo oops >&2; echo $PRICE; exec sleep 60")
		web := app.Container("web")
		web.Environment = []deploykit.TemplateEnv{{Name: "PRICE", Value: new("$5")}}
		web.Mounts = []deploykit.TemplateMount{
			{Volume: "data", Path: "/data"},
			{File: "files/greeting", Path: "/etc/greeting", ReadOnly: true},
		}
		app.Files = []deploykit.TemplateFile{{Path: "files/greeting", Content: []byte("hello\n")}}

		c := mustStart(t, engine, app)
		if c.Status != deploykit.ContainerRunning || c.Hash != app.ContainerHash(web) || c.DeploymentID != app.DeploymentID || c.ExitCode != nil {
			t.Errorf("container=%+v", c)
		}
		var out []string
		waitFor(t, "3 lines", func() bool {
			out = nil
			mustReadLogs(t, engine, c, deploykit.LogFilter{}, func(line *deploykit.LogLine) {
				out = append(out, line.Text)
				if line.Stderr != (line.Text == "oops") || line.Container != "web" || time.Since(line.Time) > time.Minute {
					t.Errorf("line=%+v", line)
				}
			})
			return len(out) == 3
		})
		slices.Sort(out)
		if !slices.Equal(out, []string{"$5", "hello", "oops"}) {
			t.Errorf("logs=%q", out)
		}

		if again, err := engine.CreateContainer(t.Context(), app, "web"); err != nil || again.ID != c.ID {
			t.Errorf("a second create made another container: %v", err)
		}
		if err := engine.DeleteContainer(t.Context(), c); err != nil {
			t.Fatal(err)
		}
		mustHaveNoFiles(t, files, app)
		if volumes, err := engine.FindVolumes(t.Context(), app.AppID); err != nil || len(volumes) != 1 {
			t.Errorf("volumes=%v err=%v: deleting a container must keep its data", volumes, err)
		}
	})

	t.Run("StartsWithoutItsNetwork", func(t *testing.T) {
		t.Parallel()
		app := newApp(t, engine, "ping -c 1 web; exec sleep 60")
		c := mustStart(t, engine, app)
		lookups := func() (found int) {
			mustReadLogs(t, engine, c, deploykit.LogFilter{}, func(line *deploykit.LogLine) {
				if strings.HasPrefix(line.Text, "PING web (") {
					found++
				}
			})
			return found
		}
		waitFor(t, "its own name to be found", func() bool { return lookups() == 1 })
		if err := engine.StopContainer(t.Context(), c, 0); err != nil {
			t.Fatal(err)
		}
		if err := engine.DeleteNetworkAndFiles(t.Context(), app.AppID); err != nil {
			t.Fatal(err)
		}
		if err := engine.StartContainer(t.Context(), c); err != nil {
			t.Fatal(err)
		}
		if c := mustFind(t, engine, app); c.Status != deploykit.ContainerRunning {
			t.Errorf("container=%+v", c)
		}
		waitFor(t, "its own name to be found again", func() bool { return lookups() == 2 })
	})

	t.Run("ErrStartDeletedContainerMakesNoNetwork", func(t *testing.T) {
		t.Parallel()
		app := newApp(t, engine, "exec sleep 60")
		c := mustStart(t, engine, app)
		if err := errors.Join(engine.DeleteContainer(t.Context(), c), engine.DeleteNetworkAndFiles(t.Context(), app.AppID)); err != nil {
			t.Fatal(err)
		}
		mustRefuse(t, engine.StartContainer(t.Context(), c), deploykit.ProblemRefused)
		if out, err := exec.Command("docker", "network", "ls", "-q", "--filter", "name="+app.AppID.String()).Output(); err != nil || len(out) > 0 {
			t.Errorf("networks=%q err=%v", out, err)
		}
	})

	t.Run("SameContainerTwice", func(t *testing.T) {
		t.Parallel()
		app := newApp(t, engine, "test $(cat /etc/greeting) = hello && exec sleep 60")
		app.Containers[0].Mounts = []deploykit.TemplateMount{{File: "templates/greeting", Path: "/etc/greeting", ReadOnly: true}}
		app.Files = []deploykit.TemplateFile{{Path: "templates/greeting", Content: []byte("hello\n")}}
		for range 2 {
			c := mustStart(t, engine, app)
			if err := engine.DeleteContainer(t.Context(), c); err != nil {
				t.Fatal(err)
			}
			if err := engine.DeleteNetworkAndFiles(t.Context(), app.AppID); err != nil {
				t.Fatal(err)
			}
		}
	})

	t.Run("ZeroAppFindsNothing", func(t *testing.T) {
		t.Parallel()
		mustStart(t, engine, newApp(t, engine, "exec sleep 60"))
		if found, err := engine.FindContainers(t.Context(), deploykit.AppID{}); err != nil || len(found) > 0 {
			t.Errorf("containers=%v err=%v", found, err)
		}
		if found, err := engine.FindVolumes(t.Context(), deploykit.AppID{}); err != nil || len(found) > 0 {
			t.Errorf("volumes=%v err=%v", found, err)
		}
	})

	t.Run("LongLineIsWhole", func(t *testing.T) {
		t.Parallel()
		app := newApp(t, engine, "head -c 40000 /dev/zero | tr '\\0' x; echo; echo end")
		app.Containers[0].RunOnce = true
		c := mustStart(t, engine, app)
		waitFor(t, "exit", func() bool { return mustFind(t, engine, app).Status == deploykit.ContainerExited })
		var lengths []int
		mustReadLogs(t, engine, c, deploykit.LogFilter{}, func(line *deploykit.LogLine) { lengths = append(lengths, len(line.Text)) })
		if !slices.Equal(lengths, []int{40000, 3}) {
			t.Errorf("lengths=%v", lengths)
		}
	})

	t.Run("ErrPortTaken", func(t *testing.T) {
		t.Parallel()
		loopback := netip.MustParseAddr("127.0.0.1")
		publish := []deploykit.PortSpec{{Container: "web", Port: 80, Protocol: deploykit.ProtocolTCP, HostIP: loopback, HostPort: freePort(t)}}
		first, second := newApp(t, engine, "exec sleep 60"), newApp(t, engine, "exec sleep 60")
		first.Ports, second.Ports = publish, publish
		mustStart(t, engine, first)
		c, err := engine.CreateContainer(t.Context(), second, "web")
		if err == nil {
			err = engine.StartContainer(t.Context(), c)
		}
		mustRefuse(t, err, deploykit.ProblemPortTaken)
	})

	t.Run("KnowsWhatItHolds", func(t *testing.T) {
		t.Parallel()
		app := newApp(t, engine, "exec sleep 60")
		app.Containers[0].Mounts = []deploykit.TemplateMount{{Volume: "data", Path: "/data"}, {Volume: "seen", Path: "/seen", ReadOnly: true}}
		app.Ports = []deploykit.PortSpec{{Container: "web", Port: 80, Protocol: deploykit.ProtocolTCP, HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: freePort(t)}}
		c := mustStart(t, engine, app)
		if !slices.Equal(c.Volumes, []string{"data"}) {
			t.Errorf("volumes=%q", c.Volumes)
		}
		if len(c.Ports) != 1 || c.Ports[0].HostPort != app.Ports[0].HostPort || c.Ports[0].Protocol != deploykit.ProtocolTCP {
			t.Errorf("ports=%+v", c.Ports)
		}
	})

	t.Run("CancelledCreateIsFound", func(t *testing.T) {
		t.Parallel()
		app := newApp(t, engine, "exec sleep 60")
		app.Containers[0].Mounts = []deploykit.TemplateMount{{Volume: "data", Path: "/data"}}
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(2*time.Millisecond, cancel)
		_, created := engine.CreateContainer(ctx, app, "web")
		found, err := engine.FindContainers(t.Context(), app.AppID)
		if err != nil || (created == nil) != (len(found) == 1) {
			t.Errorf("created err=%v, found=%d err=%v", created, len(found), err)
		}
	})

	t.Run("ErrRefusedCreateLeavesNoFiles", func(t *testing.T) {
		t.Parallel()
		app := newApp(t, engine, "exec sleep 60")
		app.Containers[0].MemoryLimit = 1
		app.Containers[0].Mounts = []deploykit.TemplateMount{{File: "templates/secret", Path: "/secret", ReadOnly: true}}
		app.Files = []deploykit.TemplateFile{{Path: "templates/secret", Content: []byte("s3cret")}}
		_, err := engine.CreateContainer(t.Context(), app, "web")
		mustRefuse(t, err, deploykit.ProblemRefused)
		mustHaveNoFiles(t, files, app)
	})

	t.Run("ErrUnwritableFileLeavesNoFiles", func(t *testing.T) {
		t.Parallel()
		app := newApp(t, engine, "exec sleep 60")
		tooLong := "templates/" + strings.Repeat("x", 300)
		app.Containers[0].Mounts = []deploykit.TemplateMount{{File: "templates/secret", Path: "/secret", ReadOnly: true}, {File: tooLong, Path: "/other", ReadOnly: true}}
		app.Files = []deploykit.TemplateFile{{Path: "templates/secret", Content: []byte("s3cret")}, {Path: tooLong}}
		_, err := engine.CreateContainer(t.Context(), app, "web")
		mustRefuse(t, err, deploykit.ProblemRefused)
		mustHaveNoFiles(t, files, app)
	})

	t.Run("ErrImageNotFound", func(t *testing.T) {
		t.Parallel()
		mustRefuse(t, engine.PullImage(t.Context(), "busybox:0.0.0-nope"), deploykit.ProblemImageNotFound)
	})

	t.Run("ErrCommandNotFound", func(t *testing.T) {
		t.Parallel()
		app := newApp(t, engine, "")
		app.Containers[0].Command = []string{"/nope"}
		c, err := engine.CreateContainer(t.Context(), app, "web")
		if err != nil {
			t.Fatal(err)
		}
		mustRefuse(t, engine.StartContainer(t.Context(), c), deploykit.ProblemRefused)
	})

	t.Run("ErrDockerAway", func(t *testing.T) {
		t.Parallel()
		if err := docker.NewEngine("unix:///nope.sock", t.TempDir()).Open(); err == nil {
			t.Error("opened without Docker")
		}
	})
}

func TestEngine_PullImage(t *testing.T) {
	t.Parallel()
	const stall = 300 * time.Millisecond
	for _, tt := range []struct {
		name    string
		message func(i int) string
		stalls  bool
	}{
		{"Slow", func(i int) string {
			return fmt.Sprintf(`{"id":"a","status":"Downloading","progressDetail":{"current":%d}}`, i)
		}, false},
		{"Stalled", func(int) string { return `{"id":"a","status":"Downloading","progressDetail":{"current":7}}` }, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mux := http.NewServeMux()
			mux.HandleFunc("GET /_ping", func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Api-Version", "1.47") })
			mux.HandleFunc("HEAD /_ping", func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Api-Version", "1.47") })
			mux.HandleFunc("GET /v1.47/images/{image}/json", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusNotFound)
				fmt.Fprint(w, `{"message":"No such image"}`)
			})
			mux.HandleFunc("POST /v1.47/images/create", func(w http.ResponseWriter, r *http.Request) {
				for i := range 30 {
					if r.Context().Err() != nil {
						return
					}
					fmt.Fprintln(w, tt.message(i))
					w.(http.Flusher).Flush()
					time.Sleep(stall / 10)
				}
			})
			server := httptest.NewServer(mux)
			defer server.Close()
			engine := docker.NewEngine("tcp://"+server.Listener.Addr().String(), t.TempDir())
			engine.PullStall = stall
			if err := engine.Open(); err != nil {
				t.Fatal(err)
			}
			defer engine.Close()
			err := engine.PullImage(t.Context(), "app")
			if !tt.stalls && err != nil {
				t.Fatal(err)
			}
			if tt.stalls {
				mustRefuse(t, err, deploykit.ProblemPullFailed)
			}
		})
	}
}

func TestReconciler_FollowLogs(t *testing.T) {
	t.Parallel()
	engine, _ := mustOpenEngine(t)
	r := deploykit.NewReconciler(engine, linux.NewAppRecordStore(t.TempDir()))
	r.PollInterval = 100 * time.Millisecond
	app := newApp(t, engine, "echo began; sleep 1; exit 1")
	first := mustStart(t, engine, app)

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	var said []string
	errEnough := errors.New("enough")
	err := r.FollowLogs(ctx, app.AppID, deploykit.LogFilter{Tail: 100}, func(line *deploykit.LogLine) error {
		said = append(said, line.Container+" "+line.Text)
		switch len(said) {
		case 3:
			next := *app
			next.Containers = []deploykit.TemplateContainer{{Name: "web", Image: busybox, Command: []string{"sh", "-c", "echo replaced; exec sleep 60"}}}
			go func() {
				if c, err := engine.CreateContainer(ctx, &next, "web"); err == nil {
					engine.StartContainer(ctx, c)
				}
				engine.DeleteContainer(ctx, first)
			}()
		default:
			if line.Text == "replaced" {
				return errEnough
			}
		}
		return nil
	})
	if !errors.Is(err, errEnough) || len(said) < 4 || said[0] != "web began" || said[2] != "web began" {
		t.Errorf("err=%v said=%q", err, said)
	}
}

func TestReconciler_FallsBackWithItsData(t *testing.T) {
	t.Parallel()
	engine, _ := mustOpenEngine(t)
	r := deploykit.NewReconciler(engine, linux.NewAppRecordStore(t.TempDir()))
	r.StartTimeout, r.StopTimeout = time.Minute, time.Second
	if err := r.Open(); err != nil {
		t.Fatal(err)
	}
	app := newApp(t, engine, "echo first >> /data/log; touch /tmp/up; exec sleep 600")
	t.Cleanup(func() { r.Close() })
	web := app.Container("web")
	web.Mounts = []deploykit.TemplateMount{{Volume: "data", Path: "/data"}}
	web.HealthCheck = &deploykit.TemplateHealthCheck{Test: []string{"CMD", "test", "-e", "/tmp/up"}, Interval: time.Second}
	apply(t, r, app)
	mustReach(t, r, app, deploykit.AppRunning)
	live := mustFind(t, engine, app)

	next := *app
	next.DeploymentID = newID[deploykit.Deployment]()
	next.Containers = []deploykit.TemplateContainer{*web, {Name: "migrate", Image: busybox, RunOnce: true, Command: []string{"sh", "-c", "exit 4"}}}
	next.Containers[0].Command = []string{"sh", "-c", "exec sleep 601"}
	apply(t, r, &next)
	if p := mustReach(t, r, &next, deploykit.AppFailed).Problem; p.Container != "migrate" || *p.ExitCode != 4 {
		t.Errorf("problem=%v", p)
	}
	waitFor(t, "the old container", func() bool {
		found, err := engine.FindContainers(t.Context(), app.AppID)
		if err != nil {
			t.Fatal(err)
		}
		up := slices.DeleteFunc(found, func(c *deploykit.Container) bool { return !c.Status.Up() })
		return len(up) == 1 && up[0].ID == live.ID && up[0].Status == deploykit.ContainerHealthy
	})
	if volumes, err := engine.FindVolumes(t.Context(), app.AppID); err != nil || len(volumes) != 1 {
		t.Errorf("volumes=%v err=%v", volumes, err)
	}
}

func mustOpenEngine(tb testing.TB) (*docker.Engine, string) {
	tb.Helper()
	if testing.Short() {
		tb.Skip("starts containers")
	}
	host, err := docker.FindHost(os.Getenv)
	if err != nil {
		tb.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		tb.Fatal(err)
	}
	files, err := os.MkdirTemp(home, ".deploykit-test-")
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { os.RemoveAll(files) })
	engine := docker.NewEngine(host, files)
	if err := engine.Open(); err != nil {
		tb.Skip("Docker isn't running")
	}
	tb.Cleanup(func() { engine.Close() })
	if err := engine.PullImage(tb.Context(), busybox); err != nil {
		tb.Fatal(err)
	}
	return engine, files
}

func mustHaveNoFiles(tb testing.TB, files string, app *deploykit.AppSpec) {
	tb.Helper()
	left, err := filepath.Glob(filepath.Join(files, "*"+app.AppID.String()+"*"))
	if err != nil || len(left) > 0 {
		tb.Errorf("files left=%v err=%v", left, err)
	}
}

func freePort(tb testing.TB) int {
	tb.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		tb.Fatal(err)
	}
	defer l.Close()
	return int(netip.MustParseAddrPort(l.Addr().String()).Port())
}

var ids deploykit.IDGenerator

func newID[K deploykit.IDKind]() deploykit.ID[K] { return deploykit.NewID[K](&ids, time.Now()) }

func newApp(tb testing.TB, engine *docker.Engine, script string) *deploykit.AppSpec {
	tb.Helper()
	app := &deploykit.AppSpec{
		AppID: newID[deploykit.App](), DeploymentID: newID[deploykit.Deployment](), Want: deploykit.WantRunning,
		Containers: []deploykit.TemplateContainer{{Name: "web", Image: busybox, Command: []string{"sh", "-c", script}}},
	}
	tb.Cleanup(func() {
		ctx := context.Background()
		found, err := engine.FindContainers(ctx, app.AppID)
		if err != nil {
			tb.Error(err)
		}
		for _, c := range found {
			if err := engine.DeleteContainer(ctx, c); err != nil {
				tb.Error(err)
			}
		}
		if err := errors.Join(engine.DeleteNetworkAndFiles(ctx, app.AppID), engine.DeleteVolumes(ctx, app.AppID)); err != nil {
			tb.Error(err)
		}
	})
	return app
}

func mustStart(tb testing.TB, engine *docker.Engine, app *deploykit.AppSpec) *deploykit.Container {
	tb.Helper()
	c, err := engine.CreateContainer(tb.Context(), app, "web")
	if err != nil {
		tb.Fatal(err)
	}
	if err := engine.StartContainer(tb.Context(), c); err != nil {
		tb.Fatal(err)
	}
	return mustFind(tb, engine, app)
}

func mustFind(tb testing.TB, engine *docker.Engine, app *deploykit.AppSpec) *deploykit.Container {
	tb.Helper()
	found, err := engine.FindContainers(tb.Context(), app.AppID)
	if err != nil || len(found) != 1 {
		tb.Fatalf("containers=%v err=%v", found, err)
	}
	return found[0]
}

func mustReadLogs(tb testing.TB, engine *docker.Engine, c *deploykit.Container, filter deploykit.LogFilter, each func(*deploykit.LogLine)) {
	tb.Helper()
	err := engine.ReadLogs(tb.Context(), c, filter, func(line *deploykit.LogLine) error {
		each(line)
		return nil
	})
	if err != nil {
		tb.Fatal(err)
	}
}

func mustRefuse(tb testing.TB, err error, code deploykit.AppProblemCode) {
	tb.Helper()
	var p *deploykit.AppProblem
	if !errors.As(err, &p) || p.Code != code {
		tb.Fatalf("err=%v, want %s", err, code)
	}
}

func apply(tb testing.TB, r *deploykit.Reconciler, app *deploykit.AppSpec) {
	tb.Helper()
	if err := r.Apply(tb.Context(), &deploykit.ServerSpec{Apps: []*deploykit.AppSpec{app}}); err != nil {
		tb.Fatal(err)
	}
}

func mustReach(tb testing.TB, r *deploykit.Reconciler, app *deploykit.AppSpec, phase deploykit.AppPhase) *deploykit.AppState {
	tb.Helper()
	ctx, cancel := context.WithTimeout(tb.Context(), 2*time.Minute)
	defer cancel()
	var last *deploykit.AppState
	errReached := errors.New("reached")
	err := r.WatchApps(ctx, func(states []*deploykit.AppState) error {
		if last = states[len(states)-1]; last.DeploymentID == app.DeploymentID && last.Phase == phase {
			return errReached
		}
		return nil
	})
	if !errors.Is(err, errReached) {
		tb.Fatalf("never %s: %v, last %+v", phase, err, last)
	}
	return last
}

func waitFor(tb testing.TB, what string, done func() bool) {
	tb.Helper()
	for deadline := time.Now().Add(30 * time.Second); !done(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			tb.Fatalf("no %s after 30 seconds", what)
		}
	}
}
