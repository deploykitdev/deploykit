package deploykit_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deploykitdev/deploykit"
)

func TestProxyKeeper_RunsOnlyWhileThereIsARoute(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newProxyFixture(t)
		f.apply(proxyRoute("a.test", 1), proxyRoute("b.test", 2))
		f.mustHaveDone("pull", "create", "join 1", "join 2", "start", "load a.test b.test")
		f.mustServe("a.test b.test")
		time.Sleep(time.Hour)
		f.mustHaveDone()

		f.apply(proxyRoute("b.test", 2))
		f.mustHaveDone("load b.test", "leave 1")
		f.apply()
		f.mustHaveDone("delete")
		f.mustServe("")
	})
}

func TestProxyKeeper_LeavesTheProxyAloneUntilItIsToldTheRoutes(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newProxyFixture(t)
		f.apply(proxyRoute("a.test", 1))
		f.keeper.Close()
		f.did = nil
		f.open()
		time.Sleep(time.Hour)
		f.mustHaveDone()
		f.apply(proxyRoute("a.test", 1))
		f.mustHaveDone("load a.test")
		f.mustServe("a.test")
	})
}

func TestProxyKeeper_DeletesTheProxyWhenToldAfterARestartThatThereAreNoRoutes(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newProxyFixture(t)
		f.apply(proxyRoute("a.test", 1))
		f.keeper.Close()
		f.did = nil
		f.open()
		f.apply()
		f.mustHaveDone("delete")
		f.mustServe("")
	})
}

func TestProxyKeeper_WaitsForCaddyToListen(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newProxyFixture(t)
		f.fail("load", &deploykit.AppProblem{Code: deploykit.ProblemRefused})
		f.apply(proxyRoute("a.test", 1))
		f.mustServe("")
		time.Sleep(f.keeper.StartTimeout - time.Second)
		f.mustServe("")
		f.fail("load", nil)
		time.Sleep(f.keeper.StartInterval)
		f.mustServe("a.test")
	})
}

func TestProxyKeeper_SaysWhenCaddyNeverListens(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newProxyFixture(t)
		f.fail("load", &deploykit.AppProblem{Code: deploykit.ProblemRefused})
		f.apply(proxyRoute("a.test", 1))
		time.Sleep(f.keeper.StartTimeout + f.keeper.StartInterval)
		f.mustServe("; refused")
	})
}

func TestProxyKeeper_KeepsServingTheOldRoutesWhenNewOnesAreRefused(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newProxyFixture(t)
		f.apply(proxyRoute("a.test", 1))
		f.fail("load", &deploykit.AppProblem{Code: deploykit.ProblemRefused})
		f.apply(proxyRoute("b.test", 2))
		f.mustServe("a.test; refused")
		if f.networks()[0] != appNumber(1) {
			t.Errorf("networks=%v: it left an app it still serves", f.networks())
		}
		f.fail("load", nil)
		time.Sleep(f.keeper.CheckInterval)
		f.mustServe("b.test")
	})
}

func TestProxyKeeper_WaitsForATakenPort(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newProxyFixture(t)
		f.fail("start", &deploykit.AppProblem{Code: deploykit.ProblemPortTaken})
		f.apply(proxyRoute("a.test", 1))
		f.mustServe("; port_taken")
		time.Sleep(f.keeper.CheckInterval)
		f.fail("start", nil)
		time.Sleep(f.keeper.CheckInterval)
		f.mustServe("a.test")
		f.mustHaveDone("pull", "create", "join 1", "start", "load a.test")
	})
}

func TestProxyKeeper_MakesAnotherWhenItsOwnWillNotStart(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newProxyFixture(t)
		f.fail("start", &deploykit.AppProblem{Code: deploykit.ProblemRefused})
		f.apply(proxyRoute("a.test", 1))
		f.mustServe("; refused")
		f.fail("start", nil)
		time.Sleep(f.keeper.CheckInterval)
		f.mustServe("a.test")
		f.mustHaveDone("pull", "create", "join 1", "delete", "pull", "create", "join 1", "start", "load a.test")
	})
}

func TestProxyKeeper_StartsAStoppedOneAndLoadsItsRoutesAgain(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newProxyFixture(t)
		f.apply(proxyRoute("a.test", 1))
		f.did = nil
		f.set(func() { f.proxy.Up = false })
		time.Sleep(f.keeper.CheckInterval)
		f.mustHaveDone("start", "load a.test")

		f.set(func() { f.proxy.StartedAt = time.Now().Add(time.Second) })
		time.Sleep(f.keeper.CheckInterval)
		f.mustHaveDone("load a.test")
	})
}

func TestProxyKeeper_AnOutageOfDockerIsNoRefusal(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newProxyFixture(t)
		f.apply(proxyRoute("a.test", 1))
		f.did = nil
		f.fail("find", errors.New("no answer"))
		time.Sleep(f.keeper.CheckInterval)
		f.mustServe("a.test; no_engine")
		f.fail("find", nil)
		time.Sleep(f.keeper.CheckInterval)
		f.mustServe("a.test")
		f.mustHaveDone()
	})
}

func TestProxyKeeper_AnOldOneServesUntilItsSuccessorIsPulled(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newProxyFixture(t)
		f.apply(proxyRoute("a.test", 1))
		f.did = nil
		f.set(func() { f.proxy.Outdated = true })
		f.fail("pull", &deploykit.AppProblem{Code: deploykit.ProblemPullFailed})
		time.Sleep(f.keeper.CheckInterval)
		f.mustServe("a.test; pull_failed")
		f.mustHaveDone()

		pulled := make(chan struct{})
		f.fail("pull", nil)
		f.set(func() { f.pulling = pulled })
		time.Sleep(f.keeper.CheckInterval)
		f.apply(proxyRoute("a.test", 1), proxyRoute("b.test", 2))
		f.mustHaveDone("join 2", "load a.test b.test")
		close(pulled)
		f.mustHaveDone("pull", "delete", "pull", "create", "join 1", "join 2", "start", "load a.test b.test")
		f.mustServe("a.test b.test")
	})
}

func TestProxyKeeper_ApplyRoutes(t *testing.T) {
	t.Parallel()
	good := proxyRoute("a.test", 1)
	with := func(change func(*deploykit.Route)) []deploykit.Route {
		r := good
		change(&r)
		return []deploykit.Route{r}
	}
	for name, routes := range map[string][]deploykit.Route{
		"NoHost":      with(func(r *deploykit.Route) { r.Host = "" }),
		"HostPattern": with(func(r *deploykit.Route) { r.Host = "*.test" }),
		"NoApp":       with(func(r *deploykit.Route) { r.AppID = deploykit.AppID{} }),
		"NoContainer": with(func(r *deploykit.Route) { r.ContainerID = "" }),
		"NoPort":      with(func(r *deploykit.Route) { r.Port = 0 }),
		"HighPort":    with(func(r *deploykit.Route) { r.Port = 65536 }),
		"HostTwice":   {good, proxyRoute("b.test", 2), proxyRoute("a.test", 2)},
	} {
		if err := deploykit.NewProxyKeeper(nil).ApplyRoutes(routes); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

type proxyFixture struct {
	t      *testing.T
	keeper *deploykit.ProxyKeeper

	mu      sync.Mutex
	proxy   *deploykit.ProxyContainer
	made    int
	errs    map[string]error
	pulling chan struct{}
	did     []string
}

var _ deploykit.ProxyEngine = (*proxyFixture)(nil)

func newProxyFixture(t *testing.T) *proxyFixture {
	f := &proxyFixture{t: t, errs: map[string]error{}}
	f.open()
	t.Cleanup(func() { f.keeper.Close() })
	return f
}

func (f *proxyFixture) open() {
	f.t.Helper()
	f.keeper = deploykit.NewProxyKeeper(f)
	if err := f.keeper.Open(); err != nil {
		f.t.Fatal(err)
	}
}

func appNumber(n int) deploykit.AppID { return deploykit.AppID{byte(n)} }

func proxyRoute(host string, app int) deploykit.Route {
	return deploykit.Route{Host: host, AppID: appNumber(app), ContainerID: fmt.Sprintf("c%d", app), Port: 80}
}

func (f *proxyFixture) do(what string, args ...any) error {
	if err := f.errs[what]; err != nil {
		return err
	}
	f.did = append(f.did, strings.TrimSpace(what+" "+strings.Trim(fmt.Sprint(args...), "[]")))
	return nil
}

func (f *proxyFixture) FindProxy(context.Context) (*deploykit.ProxyContainer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.errs["find"] != nil || f.proxy == nil {
		return nil, f.errs["find"]
	}
	found := *f.proxy
	found.AppNetworks = slices.Clone(f.proxy.AppNetworks)
	return &found, nil
}

func (f *proxyFixture) PullProxy(ctx context.Context) error {
	f.mu.Lock()
	pulling := f.pulling
	f.mu.Unlock()
	if pulling != nil {
		select {
		case <-pulling:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.do("pull")
}

func (f *proxyFixture) CreateProxy(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.proxy != nil {
		return errors.New("there is a proxy already")
	}
	f.made++
	f.proxy = &deploykit.ProxyContainer{ID: fmt.Sprintf("proxy%d", f.made)}
	return f.do("create")
}

func (f *proxyFixture) StartProxy(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.do("start"); err != nil {
		return err
	}
	f.proxy.Up, f.proxy.StartedAt = true, time.Now()
	return nil
}

func (f *proxyFixture) DeleteProxyButItsCertificates(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.proxy == nil {
		return nil
	}
	f.proxy = nil
	return f.do("delete")
}

func (f *proxyFixture) JoinAppNetwork(_ context.Context, id deploykit.AppID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.proxy.AppNetworks = append(f.proxy.AppNetworks, id)
	return f.do("join", id[0])
}

func (f *proxyFixture) LeaveAppNetwork(_ context.Context, id deploykit.AppID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.proxy.AppNetworks = slices.DeleteFunc(f.proxy.AppNetworks, func(x deploykit.AppID) bool { return x == id })
	return f.do("leave", id[0])
}

func (f *proxyFixture) LoadRoutes(_ context.Context, routes []deploykit.Route) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.do("load", hostsOf(routes))
}

func hostsOf(routes []deploykit.Route) string {
	var hosts []string
	for _, r := range routes {
		hosts = append(hosts, r.Host)
	}
	return strings.Join(hosts, " ")
}

func (f *proxyFixture) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *proxyFixture) fail(what string, err error) { f.set(func() { f.errs[what] = err }) }

func (f *proxyFixture) networks() []deploykit.AppID {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.proxy.AppNetworks)
}

func (f *proxyFixture) apply(routes ...deploykit.Route) {
	f.t.Helper()
	if err := f.keeper.ApplyRoutes(routes); err != nil {
		f.t.Fatal(err)
	}
	synctest.Wait()
}

func (f *proxyFixture) mustHaveDone(want ...string) {
	f.t.Helper()
	synctest.Wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Equal(f.did, want) {
		f.t.Fatalf("did %q, want %q", f.did, want)
	}
	f.did = nil
}

func (f *proxyFixture) mustServe(want string) {
	f.t.Helper()
	synctest.Wait()
	ctx, cancel := context.WithCancel(f.t.Context())
	cancel()
	got := "nothing reported"
	f.keeper.WatchProxy(ctx, func(r *deploykit.ProxyReport) error {
		got = hostsOf(r.Serving)
		if r.Problem != nil {
			got += "; " + string(r.Problem.Code)
		}
		return nil
	})
	if got != want {
		f.t.Fatalf("serves %q, want %q", got, want)
	}
}
