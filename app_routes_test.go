package deploykit_test

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deploykitdev/deploykit"
)

func testRoutes(t *testing.T, name string, test func(t *testing.T, e *fakeEngine, p *fakeProxy, r *deploykit.Reconciler)) {
	t.Run(name, func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			e := newFakeEngine()
			p := &fakeProxy{e: e}
			r, closeBoth := mustOpenWithProxy(t, e, p)
			defer closeBoth()
			test(t, e, p, r)
		})
	})
}

func newStatelessShop() *deploykit.AppSpec { return withoutUploads(newShop()) }

func indexOf(actions []string, action string) int { return slices.Index(actions, action) }

func TestReconciler_Routes(t *testing.T) {
	t.Parallel()

	testRoutes(t, "MoveOnceTheNewContainerWorksWithoutWaitingForTheRest", func(t *testing.T, e *fakeEngine, p *fakeProxy, r *deploykit.Reconciler) {
		e.behave("worker", "shop:2", deploykit.ContainerStarting)
		e.behave("web", "shop:2", deploykit.ContainerStarting)
		app := newStatelessShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		mustApply(t, r, newVersion(app, "shop:2"))
		time.Sleep(time.Minute)
		p.mustLead(t, shopHost, "web shop:1")
		e.behave("web", "shop:2", deploykit.ContainerHealthy)
		e.becomeOf("web", "shop:2", deploykit.ContainerHealthy)
		time.Sleep(2 * r.PollInterval)
		p.mustLead(t, shopHost, "web shop:2")
		if !e.has("web", "shop:1") {
			t.Error("the old version is gone before the deployment is live")
		}
	})

	testRoutes(t, "WithoutAHealthCheckTheNewContainerHasToStayUp", func(t *testing.T, _ *fakeEngine, p *fakeProxy, r *deploykit.Reconciler) {
		app := newStatelessShop()
		app.Container("web").HealthCheck = nil
		mustApply(t, r, app)
		time.Sleep(r.MinUptime / 2)
		p.mustLead(t, shopHost, "web shop:1")
		mustReach(t, r, app, deploykit.AppRunning)
		mustApply(t, r, newVersion(app, "shop:2"))
		time.Sleep(r.MinUptime - r.PollInterval)
		p.mustLead(t, shopHost, "web shop:1")
		time.Sleep(2 * r.PollInterval)
		p.mustLead(t, shopHost, "web shop:2")
	})

	testRoutes(t, "GoBackBeforeAFailedVersionIsStopped", func(t *testing.T, e *fakeEngine, p *fakeProxy, r *deploykit.Reconciler) {
		e.behave("worker", "shop:2", deploykit.ContainerRestarting)
		app := newStatelessShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		bad := newVersion(app, "shop:2")
		mustApply(t, r, bad)
		time.Sleep(r.StartTimeout - time.Second)
		p.mustLead(t, shopHost, "web shop:2")
		e.clearLog()
		mustReach(t, r, bad, deploykit.AppFailed)
		p.mustLead(t, shopHost, "web shop:1")
		if did := e.logged(); indexOf(did, "proxy load") < 0 || indexOf(did, "proxy load") > indexOf(did, "stop web") {
			t.Errorf("did %q, want the route moved before web is stopped", did)
		}
	})

	testRoutes(t, "TheOldContainerFinishesItsRequests", func(t *testing.T, e *fakeEngine, p *fakeProxy, r *deploykit.Reconciler) {
		app := newStatelessShop()
		app.Container("worker").HealthCheck = app.Container("web").HealthCheck
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		next := newVersion(app, "shop:2")
		mustApply(t, r, next)
		synctest.Wait()
		for range 60 {
			if p.leadsTo(shopHost) == "web shop:2" {
				break
			}
			time.Sleep(time.Second)
		}
		moved := time.Now()
		time.Sleep(r.DrainTime - time.Second)
		if !e.isUp("web", "shop:1") {
			t.Fatalf("stopped within %s of its last request", time.Since(moved))
		}
		time.Sleep(r.MinUptime + r.PollInterval)
		if e.isUp("web", "shop:1") {
			t.Error("the old container was never stopped")
		}
	})

	testRoutes(t, "OfTwoThatHaveJustStartedTheLastGoodVersionGoesFirst", func(t *testing.T, e *fakeEngine, p *fakeProxy, r *deploykit.Reconciler) {
		app := newStatelessShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		for _, version := range []string{"shop:1", "shop:2"} {
			e.behave("web", version, deploykit.ContainerStarting)
		}
		e.becomeOf("web", "shop:1", deploykit.ContainerStarting)
		mustApply(t, r, newVersion(app, "shop:2"))
		time.Sleep(time.Minute)
		if !e.isUp("web", "shop:2") {
			t.Fatal("the new version hasn't started")
		}
		p.mustLead(t, shopHost, "web shop:1")
	})

	testRoutes(t, "AContainerInTheWayOfItsSuccessorLeavesTheRoutesFirst", func(t *testing.T, e *fakeEngine, _ *fakeProxy, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.clearLog()
		next := newVersion(app, "shop:2")
		mustApply(t, r, next)
		mustReach(t, r, next, deploykit.AppRunning)
		if did := e.logged(); indexOf(did, "proxy load") < 0 || indexOf(did, "proxy load") > indexOf(did, "stop web") {
			t.Errorf("did %q, want the route gone before web is stopped", did)
		}
	})

	testRoutes(t, "AStoppedAppKeepsItsHostAndLeadsNowhere", func(t *testing.T, e *fakeEngine, p *fakeProxy, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.clearLog()
		stopped := *app
		stopped.Want = deploykit.WantStopped
		mustApply(t, r, &stopped)
		mustReach(t, r, app, deploykit.AppStopped)
		p.mustLead(t, shopHost, "nowhere")
		if did := e.logged(); did[0] != "proxy load" {
			t.Errorf("did %q, want the route gone first", did)
		}
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		p.mustLead(t, shopHost, "web shop:1")
	})

	testRoutes(t, "TheProxyLeavesARemovedAppsNetworkFirst", func(t *testing.T, e *fakeEngine, _ *fakeProxy, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.clearLog()
		mustApply(t, r, &deploykit.AppSpec{AppID: app.AppID, Want: deploykit.WantRemoved})
		mustReachPhase(t, r, app.AppID, deploykit.DeploymentID{}, deploykit.AppRemoved)
		did := e.logged()
		if gone := indexOf(did, "proxy delete"); gone < 0 || gone > indexOf(did, "delete network") {
			t.Errorf("did %q, want the last app's proxy gone before its network", did)
		}
	})

	testRoutes(t, "TheProxyLeavesOnlyTheRemovedAppsNetwork", func(t *testing.T, e *fakeEngine, p *fakeProxy, r *deploykit.Reconciler) {
		app, other := newShop(), newShop()
		other.Domains[0].Host = "other.test"
		mustApply(t, r, app, other)
		mustReach(t, r, app, deploykit.AppRunning)
		mustReach(t, r, other, deploykit.AppRunning)
		e.clearLog()
		p.leavingTakes = time.Second
		mustApply(t, r, &deploykit.AppSpec{AppID: app.AppID, Want: deploykit.WantRemoved})
		mustReachPhase(t, r, app.AppID, deploykit.DeploymentID{}, deploykit.AppRemoved)
		did := e.logged()
		if left := indexOf(did, "proxy leave"); left < 0 || left > indexOf(did, "delete network") {
			t.Errorf("did %q, want the network left before it is deleted", did)
		}
		p.mustLead(t, shopHost, "unknown host")
		p.mustLead(t, "other.test", "web shop:1")
	})

	testRoutes(t, "AProxyThatCannotConfirmKeepsNothingFromStopping", func(t *testing.T, e *fakeEngine, _ *fakeProxy, r *deploykit.Reconciler) {
		app := newShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.refuse("proxy load", &deploykit.AppProblem{Code: deploykit.ProblemRefused})
		stopped := *app
		stopped.Want = deploykit.WantStopped
		mustApply(t, r, &stopped)
		time.Sleep(r.LeaveTimeout - time.Second)
		if !e.runs("web") {
			t.Error("web was stopped while the proxy still led to it")
		}
		time.Sleep(2 * time.Second)
		if e.runs("web") {
			t.Error("a proxy that refuses its routes kept web running")
		}
	})

	testRoutes(t, "AContainerWithoutADomainWaitsForNoProxy", func(t *testing.T, e *fakeEngine, p *fakeProxy, r *deploykit.Reconciler) {
		app := newShop()
		app.Domains[0].Container = "worker"
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)
		e.refuse("proxy load", &deploykit.AppProblem{Code: deploykit.ProblemRefused})
		p.restart()
		time.Sleep(time.Minute)
		began := time.Now()
		next := newVersion(app, "shop:2")
		mustApply(t, r, next)
		for !e.isUp("web", "shop:2") && time.Since(began) < time.Minute {
			time.Sleep(time.Second)
		}
		if waited := time.Since(began); waited >= r.LeaveTimeout {
			t.Errorf("replacing web took %s, though nothing leads to it", waited)
		}
	})

	testRoutes(t, "ANewDomainIsServedAndAnOldOneGoesOnlyOnceTheDeploymentIsLive", func(t *testing.T, e *fakeEngine, p *fakeProxy, r *deploykit.Reconciler) {
		app := newStatelessShop()
		mustApply(t, r, app)
		mustReach(t, r, app, deploykit.AppRunning)

		moved := newVersion(app, "shop:2")
		moved.Domains = []deploykit.DomainSpec{{Host: "new.test", Container: "web", Port: 3000}}
		e.behave("worker", "shop:2", deploykit.ContainerRestarting)
		mustApply(t, r, moved)
		mustReach(t, r, moved, deploykit.AppFailed)
		p.mustLead(t, shopHost, "web shop:1")

		moved = newVersion(moved, "shop:3")
		mustApply(t, r, moved)
		mustReach(t, r, moved, deploykit.AppRunning)
		p.mustLead(t, shopHost, "unknown host")
		p.mustLead(t, "new.test", "web shop:3")
	})

	testRoutes(t, "AHostTwoAppsClaimGoesToTheOneThatAnswers", func(t *testing.T, e *fakeEngine, p *fakeProxy, r *deploykit.Reconciler) {
		older, newer := newVersion(newShop(), "shop:older"), newVersion(newShop(), "shop:newer")
		e.behave("web", "shop:older", deploykit.ContainerUnhealthy)
		mustApply(t, r, older, newer)
		mustReach(t, r, newer, deploykit.AppRunning)
		p.mustLead(t, shopHost, "web shop:newer")
		e.becomeOf("web", "shop:older", deploykit.ContainerHealthy)
		time.Sleep(time.Minute)
		p.mustLead(t, shopHost, "web shop:older")
	})
}

func TestReconciler_KeepsRoutesAcrossARestart(t *testing.T) {
	t.Parallel()

	open := func(t *testing.T) (e *fakeEngine, p *fakeProxy, a, b *deploykit.AppSpec, restart func() *deploykit.Reconciler) {
		e = newFakeEngine()
		p = &fakeProxy{e: e}
		r, closeBoth := mustOpenWithProxy(t, e, p)
		a, b = newShop(), newShop()
		a.Domains[0].Host, b.Domains[0].Host = "a.test", "b.test"
		mustApply(t, r, a, b)
		mustReach(t, r, a, deploykit.AppRunning)
		mustReach(t, r, b, deploykit.AppRunning)
		t.Cleanup(func() { closeBoth() })
		return e, p, a, b, func() *deploykit.Reconciler {
			closeBoth()
			p.changes = nil
			r, closeBoth = mustOpenWithProxy(t, e, p)
			return r
		}
	}

	t.Run("UntilEveryAppHasReported", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			e, p, _, _, restart := open(t)
			e.goDown()
			restart()
			time.Sleep(time.Hour)
			e.recover()
			time.Sleep(time.Minute)
			synctest.Wait()
			for _, change := range p.changes {
				if change != "a.test web shop:1" && change != "b.test web shop:1" {
					t.Errorf("%s", change)
				}
			}
			if len(p.changes) != 2 {
				t.Errorf("changes=%q, want both routes at once", p.changes)
			}
		})
	})

	t.Run("AtMostAMinuteForAnAppThatCannotReport", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			e, p, a, _, restart := open(t)
			e.breakSpec(a.AppID)
			r := restart()
			time.Sleep(r.HoldRoutesFor - time.Second)
			p.mustLead(t, "a.test", "web shop:1")
			time.Sleep(2 * time.Second)
			p.mustLead(t, "a.test", "unknown host")
			p.mustLead(t, "b.test", "web shop:1")
			mustApply(t, r, a)
			time.Sleep(time.Second)
			p.mustLead(t, "a.test", "web shop:1")
		})
	})

	t.Run("OfAnAppWhoseRecordIsUnreadable", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			e, p, a, _, restart := open(t)
			e.breakRecord(a.AppID)
			r := restart()
			time.Sleep(2 * r.HoldRoutesFor)
			p.mustLead(t, "a.test", "web shop:1")
			p.mustLead(t, "b.test", "web shop:1")
		})
	})

	t.Run("OfAnAgentThatKnowsNoApps", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			e, p, a, b, restart := open(t)
			e.forgetSpecs()
			r := restart()
			time.Sleep(time.Hour)
			p.mustLead(t, "a.test", "web shop:1")
			mustApply(t, r)
			time.Sleep(time.Hour)
			p.mustLead(t, "b.test", "web shop:1")
			mustApply(t, r, a, b)
			time.Sleep(time.Minute)
			synctest.Wait()
			if !slices.Equal(p.changes, []string{"a.test web shop:1", "b.test web shop:1"}) {
				t.Errorf("changes=%q, want both routes at once", p.changes)
			}
		})
	})
}

func TestProxyKeeper_WaitUntilNetworkLeft(t *testing.T) {
	t.Parallel()
	hasLeft := func(f *proxyFixture, app int) bool {
		ctx, cancel := context.WithTimeout(f.t.Context(), time.Millisecond)
		defer cancel()
		return f.keeper.WaitUntilNetworkLeft(ctx, appNumber(app)) == nil
	}
	t.Run("JoinedForRoutesThatWereRefused", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newProxyFixture(t)
			f.apply(proxyRoute("a.test", 1))
			if hasLeft(f, 1) || !hasLeft(f, 2) {
				t.Error("want it in the network of app 1 only")
			}
			f.fail("load", &deploykit.AppProblem{Code: deploykit.ProblemRefused})
			f.apply(proxyRoute("a.test", 1), proxyRoute("b.test", 2))
			if hasLeft(f, 2) {
				t.Error("it joined the network of app 2 and says it isn't there")
			}
		})
	})
	t.Run("ByAProxyThatCannotStart", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newProxyFixture(t)
			f.fail("start", &deploykit.AppProblem{Code: deploykit.ProblemPortTaken})
			f.apply(proxyRoute("a.test", 1), proxyRoute("b.test", 2))
			f.apply(proxyRoute("b.test", 2))
			if !hasLeft(f, 1) || slices.Contains(f.networks(), appNumber(1)) {
				t.Errorf("networks=%v, want app 1 left, or it can never be removed", f.networks())
			}
		})
	})
}

func TestProxyKeeper_LoadsNoRoutesThatAreNoLongerWanted(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newProxyFixture(t)
		joining := make(chan struct{})
		f.set(func() { f.joining = joining })
		f.apply(proxyRoute("a.test", 1))
		f.apply(proxyRoute("b.test", 2))
		close(joining)
		f.mustHaveDone("pull", "create", "join 1", "start", "join 2", "load b.test", "leave 1")
	})
}

func TestProxyKeeper_WaitUntilContainerLeft(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newProxyFixture(t)
		hasLeft := func(containerID string) bool {
			ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
			defer cancel()
			_, err := f.keeper.WaitUntilContainerLeft(ctx, containerID)
			return err == nil
		}
		if hasLeft("c1") {
			t.Error("left a proxy nobody has looked at")
		}
		f.apply(proxyRoute("a.test", 1))
		if hasLeft("c1") || !hasLeft("c2") {
			t.Error("want only c1 in the routes")
		}

		f.set(func() { f.proxy.Up = false })
		f.fail("start", context.DeadlineExceeded)
		time.Sleep(f.keeper.CheckInterval)
		if hasLeft("c2") {
			t.Error("left a proxy that may have started with its old routes")
		}
		f.fail("start", nil)
		time.Sleep(f.keeper.CheckInterval)

		loading := make(chan struct{})
		f.set(func() { f.loading = loading })
		f.apply(proxyRoute("a.test", 2))
		f.apply(proxyRoute("a.test", 1))
		if hasLeft("c2") {
			t.Error("left while a load that leads to it is under way")
		}
		close(loading)
		synctest.Wait()
		if !hasLeft("c2") || hasLeft("c1") {
			t.Error("want c1 back in the routes")
		}

		f.fail("load", context.DeadlineExceeded)
		f.apply(proxyRoute("a.test", 2))
		f.apply(proxyRoute("a.test", 1))
		if hasLeft("c2") {
			t.Error("left while nobody knows how the load that leads to it ended")
		}
		f.fail("load", nil)
		time.Sleep(f.keeper.CheckInterval)
		if !hasLeft("c2") {
			t.Error("the routes that lead away from it were not loaded again")
		}
	})
}

func TestAppSpec_ValidateDomains(t *testing.T) {
	t.Parallel()
	for name, domains := range map[string][]deploykit.DomainSpec{
		"NoHost":           {{Container: "web", Port: 80}},
		"IPAddress":        {{Host: "10.0.0.5", Container: "web", Port: 80}},
		"UnknownContainer": {{Host: shopHost, Container: "nope", Port: 80}},
		"NoPort":           {{Host: shopHost, Container: "web"}},
		"HostTwice":        {{Host: shopHost, Container: "web", Port: 80}, {Host: shopHost, Container: "web", Port: 81}},
	} {
		app := newShop()
		app.Domains = domains
		if err := app.Validate(); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if err := newShop().Validate(); err != nil {
		t.Error(err)
	}
}

func TestTemplate_DomainsThroughProxy(t *testing.T) {
	t.Parallel()
	template := &deploykit.Template{Domains: []deploykit.TemplateDomain{
		{Name: "web", Container: "app", Port: 3000}, {Name: "admin", Container: "app", Port: 3001},
	}}
	got := template.DomainsThroughProxy([]deploykit.AppDomain{{Name: "web", Host: shopHost}, {Name: "admin", Host: "10.0.0.5", HostPort: 8080}})
	if want := []deploykit.DomainSpec{{Host: shopHost, Container: "app", Port: 3000}}; !slices.Equal(got, want) {
		t.Errorf("domains=%+v, want %+v", got, want)
	}
}
