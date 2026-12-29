import assert from "node:assert/strict";
import { test } from "node:test";
import type { App, AppProblem, AppState, ContainerState, Deployment } from "../../api.ts";
import { awayText, failedContainerStatus, isComingUp, progressSteps, progressTitle, trouble } from "./progress.ts";

const container = (name: string, ready: boolean): ContainerState => ({ name, status: ready ? "healthy" : "starting", ready });
const app = (state?: Partial<AppState>, rest: Partial<App> = {}): App => ({
  id: "app_1",
  organizationId: "org_1",
  serverId: "srv_1",
  name: "Shop",
  template: "shop",
  domains: [],
  ports: [],
  want: "running",
  deploymentId: "dep_2",
  state: state && { deploymentId: "dep_2", phase: "running", containers: [], ...state },
  createdAt: "2026-12-27T08:00:00Z",
  updatedAt: "2026-12-27T08:00:00Z",
  ...rest,
});
const deployment = (d: Partial<Deployment>): Deployment => ({ id: "dep_2", appId: "app_1", version: "2.0", domains: [], ports: [], status: "in_progress", hasPlan: true, createdAt: "2026-12-27T08:00:00Z", ...d });
const exited: AppProblem = { code: "exited", message: "web ended with code 1.", container: "web" };
const states = (a: App) => progressSteps(a).map((s) => s.state);

test("images download before services start", () => {
  assert.deepEqual(states(app()), ["waiting", "waiting"]);
  assert.deepEqual(states(app({ phase: "pulling" })), ["running", "waiting"]);
  assert.deepEqual(states(app({ phase: "starting" })), ["done", "running"]);
});

test("a report about the deployment before says nothing about this one", () => {
  const before = app({ deploymentId: "dep_1", phase: "failed", problem: exited });
  assert.deepEqual(states(before), ["waiting", "waiting"]);
  assert.equal(trouble(before), undefined);
});

test("several services say how many are ready", () => {
  assert.equal(progressSteps(app({ phase: "starting", containers: [container("web", false), container("db", true)] }))[1].note, "1 of 2 ready");
  assert.equal(progressSteps(app({ phase: "starting", containers: [container("web", false)] }))[1].note, undefined);
});

test("only an app that should run and doesn't yet is coming up", () => {
  assert.equal(isComingUp(app()), true);
  assert.equal(isComingUp(app({ phase: "running" })), false);
  assert.equal(isComingUp(app({ phase: "running" }, { want: "stopped" })), false);
  assert.equal(isComingUp(app({ phase: "removing" }, { want: "removed" })), false);
});

test("the first deployment is the install, and starting a stopped app is neither", () => {
  assert.equal(progressTitle(app(), deployment({})), "Installing");
  assert.equal(progressTitle(app(), deployment({ createdAt: "2026-12-28T08:00:00Z" })), "Deploying");
  assert.equal(progressTitle(app(), deployment({ status: "succeeded" })), "Starting");
});

test("a failure offers another try and says whether the previous version runs", () => {
  const down = trouble(app({ phase: "failed", problem: exited }));
  assert.deepEqual([down?.status, down?.title, down?.canTryAgain], ["error", "Shop couldn't start", true]);
  const back = trouble(app({ phase: "failed", problem: exited, wentBackTo: [container("web", true)] }));
  assert.deepEqual([back?.status, back?.title, back?.text, back?.canTryAgain], ["warning", "The new deployment couldn't start", "web ended with code 1. The previous one is still running.", true]);
  const comingBack = trouble(app({ phase: "failed", problem: exited, wentBackTo: [container("web", false)] }));
  assert.match(comingBack?.text ?? "", /is bringing the previous one back/);
});

test("a problem on the way is a warning without another try", () => {
  const retried = trouble(app({ phase: "pulling", problem: { code: "pull_failed", message: "Couldn't download." } }));
  assert.deepEqual([retried?.status, retried?.canTryAgain], ["warning", false]);
});

test("a stopped or removed app reports only what keeps the server from acting", () => {
  assert.equal(trouble(app({ phase: "failed", problem: exited }, { want: "removed" })), undefined);
  assert.equal(trouble(app({ phase: "removing", problem: { code: "no_engine", message: "Docker isn't answering." } }, { want: "removed" }))?.canTryAgain, false);
  const refused = trouble(app({ phase: "removing", problem: { code: "refused", message: "Docker refused.", output: "device or resource busy" } }, { want: "removed" }));
  assert.deepEqual([refused?.status, refused?.output], ["warning", "device or resource busy"]);
  assert.equal(trouble(app({ phase: "pulling", problem: { code: "pull_failed", message: "Couldn't download." } }, { want: "stopped" })), undefined);
});

test("nothing in a version that failed is still waiting", () => {
  assert.equal(failedContainerStatus({ name: "web", status: "waiting", ready: false }).label, "Not started");
  assert.equal(failedContainerStatus({ name: "web", status: "exited", ready: false, exitCode: 1 }).label, "Ended with code 1");
});

test("a failed version may still come up only while all that isn't ready is up and never crashed", () => {
  const timedOut: AppProblem = { code: "timed_out", message: "db took too long to get ready.", container: "db" };
  const late = (...containers: ContainerState[]) => trouble(app({ phase: "failed", problem: timedOut, containers }));
  const title = (...containers: ContainerState[]) => late(...containers)?.title;
  assert.equal(title(container("db", false), container("cache", true)), "Shop is taking longer than usual");
  assert.equal(late(container("db", false), container("cache", true))?.canTryAgain, true);
  assert.equal(title(container("db", false), { name: "web", status: "waiting", ready: false }), "Shop couldn't start");
  assert.equal(title({ ...container("db", false), restarts: 3 }), "Shop couldn't start");
});

test("a taken port is told apart from other failures", () => {
  assert.equal(trouble(app({ phase: "failed", problem: { code: "port_taken", message: "Taken." } }))?.portTaken, true);
  assert.equal(trouble(app({ phase: "failed", problem: exited }))?.portTaken, false);
});

test("while the server is away, the page says what happens once it is back", () => {
  const up: Partial<AppState> = { phase: "running", containers: [container("web", true)] };
  const cases: [App, RegExp][] = [
    [app(up), /last reported/],
    [app(up, { want: "stopped" }), /^The app stops/],
    [app({ ...up, deploymentId: "dep_1" }), /^The new deployment starts .* keeps running/],
    [app(), /^The app starts/],
    [app({ phase: "stopped" }), /^The app starts/],
    [app({ phase: "stopped" }, { want: "stopped" }), /last reported/],
    [app(up, { want: "removed" }), /^The app is removed/],
  ];
  for (const [a, text] of cases) assert.match(awayText(a), text);
});
