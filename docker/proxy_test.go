package docker_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/docker"
	"github.com/deploykitdev/deploykit/internal/enginetest"
)

const caddy = "caddy:2.11.9"

func TestProxy_SwitchesToAnotherApp(t *testing.T) {
	t.Parallel()
	f := newProxyFixture(t)
	first, second := f.web("first"), f.web("second")
	f.serve(first.route("app.test"))
	f.mustAnswer("app.test", "first")
	f.serve(second.route("app.test"))
	if answer, _, err := f.get("app.test"); err != nil || !strings.HasPrefix(answer, "second ") {
		t.Errorf("answer=%q err=%v, want the second app as soon as it is reported", answer, err)
	}
	if _, status, err := f.get("other.test"); err != nil || status != http.StatusNotFound {
		t.Errorf("a host without a route: status=%d err=%v", status, err)
	}
	waitFor(t, "leaving the first app's network", func() bool {
		return slices.Equal(f.mustFind().AppNetworks, []deploykit.AppID{second.app.AppID})
	})
}

func TestProxy_KeepsItsGatewayWhenItJoinsAnotherNetwork(t *testing.T) {
	t.Parallel()
	f := newProxyFixture(t)
	f.serve(f.web("first").route("app.test"))
	f.keeper.Close()
	gateway := func() string {
		first, _, _ := strings.Cut(mustDocker(t, "exec", f.proxy.Name, "ip", "route"), "\n")
		return first
	}
	before := gateway()
	network := mustDocker(t, "network", "ls", "-q", "--filter", "label=deploykit.dev/proxy="+f.proxy.Name)
	if own := mustDocker(t, "network", "inspect", "-f", "{{(index .IPAM.Config 0).Gateway}}", network); !strings.Contains(before, "via "+own+" ") {
		t.Errorf("default route %q doesn't lead through its own network's gateway %s", before, own)
	}
	if err := f.proxy.JoinAppNetwork(t.Context(), f.web("second").app.AppID); err != nil {
		t.Fatal(err)
	}
	if after := gateway(); after != before {
		t.Errorf("default route %q became %q", before, after)
	}
}

func TestProxy_TellsTheAppWhoAsks(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" {
		t.Skip("Docker Desktop hides who asks")
	}
	f := newProxyFixture(t)
	f.serve(f.web("web").route("app.test"))

	t.Run("IPv4", func(t *testing.T) {
		f.mustAnswer("app.test", "web "+f.host.String())
	})
	t.Run("IPv6", func(t *testing.T) {
		if _, err := os.Stat("/proc/net/if_inet6"); err != nil {
			if os.Getenv("CI") != "" {
				t.Fatal("the kernel has no IPv6, and only CI is sure to test it")
			}
			t.Skip("the kernel has no IPv6")
		}
		network := f.proxy.Name + "-client"
		mustDocker(t, "network", "create", "--ipv6", network)
		t.Cleanup(func() { mustDocker(t, "network", "rm", network) })
		id := mustDocker(t, "run", "-d", "--network", network, busybox, "sleep", "600")
		t.Cleanup(func() { mustDocker(t, "rm", "-f", id) })
		ours, err := netip.ParseAddr(mustDocker(t, "network", "inspect", "-f", `{{range .IPAM.Config}}{{if ge (len .Gateway) 16}}{{.Gateway}}{{end}}{{end}}`, network))
		if err != nil || !ours.Is6() {
			t.Fatalf("address=%s err=%v", ours, err)
		}
		f := *f
		f.host = ours
		f.mustAnswer("app.test", "web "+ours.String())
	})
}

func TestProxy_ServesOnWithoutAnyoneAfterARestart(t *testing.T) {
	t.Parallel()
	f := newProxyFixture(t)
	f.serve(f.web("web").route("app.test"))
	f.keeper.Close()
	mustDocker(t, "restart", "-t", "1", f.proxy.Name)
	f.mustAnswer("app.test", "web")
}

func TestProxy_IsPutBackWhenStoppedOrDeleted(t *testing.T) {
	t.Parallel()
	f := newProxyFixture(t)
	f.serve(f.web("web").route("app.test"))
	for _, args := range [][]string{{"pause"}, {"stop", "-t", "1"}, {"rm", "-f"}} {
		mustDocker(t, append(args, f.proxy.Name)...)
		f.mustAnswer("app.test", "web")
	}
}

func TestProxy_ReplacesOneMadeByAnotherVersion(t *testing.T) {
	t.Parallel()
	f := newProxyFixture(t)
	f.serve(f.web("web").route("app.test"))
	before := f.mustFind()
	f.keeper.Close()
	f.proxy.HTTPSPort = enginetest.HoldPort(t)
	if found := f.mustFind(); !found.Outdated {
		t.Errorf("found=%+v, want it outdated", found)
	}
	f.open()
	f.serve(f.web("next").route("app.test"))
	f.mustAnswer("app.test", "next")
	waitFor(t, "another container", func() bool {
		found, err := f.proxy.FindProxy(t.Context())
		return err == nil && found != nil && found.ID != before.ID && found.Up && !found.Outdated
	})
	f.mustAnswer("app.test", "next")
}

func TestProxy_LeavesWhatHoldsItsPortAlone(t *testing.T) {
	t.Parallel()
	f := newProxyFixture(t)
	other, err := net.Listen("tcp", ":"+strconv.Itoa(f.proxy.HTTPPort))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	route := f.web("web").route("app.test")
	f.apply(route)
	f.mustReport("a taken port", func(r *deploykit.ProxyReport) bool {
		return r.Problem != nil && r.Problem.Code == deploykit.ProblemPortTaken && len(r.Serving) == 0
	})
	c, err := net.Dial("tcp", other.Addr().String())
	if err != nil {
		t.Fatalf("what held the port is gone: %v", err)
	}
	c.Close()
	other.Close()
	f.serve(route)
	f.mustAnswer("app.test", "web")
}

func TestProxy_ServesTheOldRoutesWhenItRefusesNewOnes(t *testing.T) {
	t.Parallel()
	f := newProxyFixture(t)
	route := f.web("web").route("app.test")
	f.serve(route)
	for range 2 {
		var refused *deploykit.AppProblem
		if err := f.proxy.LoadConfig(t.Context(), `{"apps":{"http":{"nope":1}}}`); !errors.As(err, &refused) || refused.Code != deploykit.ProblemRefused || !strings.Contains(refused.Detail, "nope") {
			t.Fatalf("err=%v", err)
		}
		f.mustAnswer("app.test", "web")
	}
	if err := f.proxy.LoadRoutes(t.Context(), []deploykit.Route{route}); err != nil {
		t.Errorf("after a refusal it takes no other: %v", err)
	}
}

func TestProxy_IsGoneWithItsLastRouteButNotItsCertificates(t *testing.T) {
	t.Parallel()
	f := newProxyFixture(t)
	f.serve(f.web("web").route("app.test"))
	f.serve()
	waitFor(t, "end of the proxy", func() bool {
		found, err := f.proxy.FindProxy(t.Context())
		return err == nil && found == nil
	})
	waitFor(t, "end of its network", func() bool {
		return mustDocker(t, "network", "ls", "-q", "--filter", "label=deploykit.dev/proxy="+f.proxy.Name) == ""
	})
	if volumes := mustDocker(t, "volume", "ls", "-q", "--filter", "label=deploykit.dev/proxy="+f.proxy.Name); volumes != f.proxy.Name {
		t.Errorf("volumes=%q", volumes)
	}
}

type proxyFixture struct {
	t      *testing.T
	engine *docker.Engine
	proxy  *docker.Proxy
	keeper *deploykit.ProxyKeeper
	host   netip.Addr
}

func newProxyFixture(t *testing.T) *proxyFixture {
	t.Helper()
	engine, _ := mustOpenEngine(t)
	enginetest.HoldNetworkSlot(t)
	f := &proxyFixture{t: t, engine: engine, proxy: docker.NewProxy(engine), host: mustFindHostAddress(t)}
	f.proxy.Name = "deploykit-test-" + strings.ToLower(newID[deploykit.App]().String())
	f.proxy.HTTPPort, f.proxy.HTTPSPort = enginetest.HoldPort(t), enginetest.HoldPort(t)
	if err := engine.PullImage(t.Context(), caddy); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := f.proxy.DeleteProxyButItsCertificates(context.Background()); err != nil {
			t.Error(err)
		}
		mustDocker(t, "volume", "rm", "-f", f.proxy.Name)
	})
	f.open()
	return f
}

func (f *proxyFixture) open() {
	f.t.Helper()
	keeper := deploykit.NewProxyKeeper(f.proxy)
	keeper.CheckInterval = 200 * time.Millisecond
	if err := keeper.Open(); err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { keeper.Close() })
	f.keeper = keeper
}

type proxiedApp struct {
	app       *deploykit.AppSpec
	container *deploykit.Container
}

func (a *proxiedApp) route(host string) deploykit.Route {
	return deploykit.Route{Host: host, AppID: a.app.AppID, ContainerID: a.container.ID, Port: 8080}
}

func (f *proxyFixture) web(name string) *proxiedApp {
	f.t.Helper()
	app := newAppInHeldSlot(f.t, f.engine, "")
	app.Containers[0].Image = caddy
	app.Containers[0].Command = []string{"caddy", "respond", "--listen", ":8080", name + " {http.request.header.X-Forwarded-For}"}
	c := mustStart(f.t, f.engine, app)
	waitFor(f.t, "app that answers", func() bool {
		return exec.Command("docker", "exec", c.ID, "wget", "-qO-", "http://127.0.0.1:8080/").Run() == nil
	})
	f.t.Cleanup(func() {
		f.keeper.Close()
		if err := f.proxy.DeleteProxyButItsCertificates(context.Background()); err != nil {
			f.t.Error(err)
		}
	})
	return &proxiedApp{app: app, container: c}
}

func (f *proxyFixture) apply(routes ...deploykit.Route) {
	f.t.Helper()
	if err := f.keeper.ApplyRoutes(routes); err != nil {
		f.t.Fatal(err)
	}
}

func (f *proxyFixture) serve(routes ...deploykit.Route) {
	f.t.Helper()
	f.apply(routes...)
	f.mustReport("report of its routes", func(r *deploykit.ProxyReport) bool {
		return r.Problem == nil && slices.Equal(r.Serving, routes)
	})
}

func (f *proxyFixture) mustReport(what string, is func(*deploykit.ProxyReport) bool) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(f.t.Context(), hung)
	defer cancel()
	errReported := errors.New("reported")
	var last *deploykit.ProxyReport
	err := f.keeper.WatchProxy(ctx, func(r *deploykit.ProxyReport) error {
		if last = r; is(r) {
			return errReported
		}
		return nil
	})
	if !errors.Is(err, errReported) {
		f.t.Fatalf("no %s: %v, last %+v", what, err, last)
	}
}

func (f *proxyFixture) mustFind() *deploykit.ProxyContainer {
	f.t.Helper()
	found, err := f.proxy.FindProxy(f.t.Context())
	if err != nil || found == nil {
		f.t.Fatalf("found=%v err=%v", found, err)
	}
	return found
}

var oneConnectionPerRequest = &http.Client{Timeout: time.Minute, Transport: &http.Transport{DisableKeepAlives: true}}

func (f *proxyFixture) get(host string) (answer string, status int, err error) {
	at := netip.AddrPortFrom(f.host, uint16(f.proxy.HTTPPort))
	req, err := http.NewRequestWithContext(f.t.Context(), http.MethodGet, "http://"+at.String(), nil)
	if err != nil {
		return "", 0, err
	}
	req.Host = host
	req.Header.Set("X-Forwarded-For", "6.6.6.6")
	res, err := oneConnectionPerRequest.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	return string(b), res.StatusCode, err
}

func (f *proxyFixture) mustAnswer(host, want string) {
	f.t.Helper()
	last := ""
	for deadline := time.Now().Add(hung); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		answer, status, err := f.get(host)
		if status == http.StatusOK && strings.HasPrefix(answer, want) {
			if strings.Contains(answer, "6.6.6.6") {
				f.t.Errorf("the app believes a forged address: %q", answer)
			}
			return
		}
		last = fmt.Sprintf("%q status=%d err=%v", answer, status, err)
	}
	f.t.Fatalf("%s answers %s, want %q", host, last, want)
}

func mustFindHostAddress(tb testing.TB) netip.Addr {
	tb.Helper()
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		tb.Fatal(err)
	}
	for _, a := range addresses {
		if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Is4() && !p.Addr().IsLoopback() {
			return p.Addr()
		}
	}
	tb.Skip("this computer has no address but its own loopback")
	return netip.Addr{}
}

func mustDocker(tb testing.TB, args ...string) string {
	tb.Helper()
	out, err := exec.Command("docker", args...).Output()
	if err != nil {
		var exit *exec.ExitError
		errors.As(err, &exit)
		tb.Fatalf("docker %s: %v %s", strings.Join(args, " "), err, cmp.Or(exit, &exec.ExitError{}).Stderr)
	}
	return strings.TrimSpace(string(out))
}
