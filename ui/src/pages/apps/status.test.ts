import assert from "node:assert/strict";
import { test } from "node:test";
import type { App, AppState, ContainerState } from "../../api.ts";
import { appStatus, containerStatus, domainAddress, domainUrl, isServing, isSettled } from "./status.ts";

const app = (state?: Partial<AppState>, extra: Partial<App> = {}): App => ({
  id: "app_1",
  organizationId: "org_1",
  serverId: "srv_1",
  name: "Uptime Kuma",
  template: "uptime-kuma",
  domains: [],
  ports: [],
  want: "running",
  deploymentId: "dep_2",
  state: state && { deploymentId: "dep_2", phase: "running", containers: [], ...state },
  createdAt: "",
  updatedAt: "",
  ...extra,
});
const up = { connected: true };
const old: ContainerState = { name: "web", status: "running", ready: true };

test("a domain on a port is plain HTTP, with an IPv6 address in brackets", () => {
  assert.equal(domainUrl({ name: "web", host: "10.0.0.5", hostPort: 3001 }), "http://10.0.0.5:3001");
  assert.equal(domainUrl({ name: "web", host: "2001:db8::1", hostPort: 3001 }), "http://[2001:db8::1]:3001");
  assert.equal(domainUrl({ name: "web", host: "app.example.com" }), "https://app.example.com");
  assert.equal(domainAddress({ name: "web", host: "nas.local", hostPort: 80 }), "nas.local:80");
});

test("appStatus says what holds the app up, the server first", () => {
  const cases: [App, string][] = [
    [app({}), "Running"],
    [app({ phase: "pulling" }), "Downloading"],
    [app({ phase: "starting" }), "Starting"],
    [app({ phase: "degraded" }), "Degraded"],
    [app({ phase: "failed" }), "Failed"],
    [app({ phase: "failed", containers: [{ name: "db", status: "starting", ready: false }] }), "Slow to start"],
    [app({ phase: "failed", wentBackTo: [old] }), "Deploy failed"],
    [app(), "Waiting for the server"],
    [app({ deploymentId: "dep_1" }), "Waiting for the server"],
    [app({}, { want: "stopped" }), "Stopping"],
    [app({ phase: "stopped" }, { want: "stopped" }), "Stopped"],
    [app({ phase: "stopped" }), "Starting"],
    [app({}, { want: "removed" }), "Removing"],
    [app({ phase: "starting", problem: { code: "no_engine", message: "" } }), "Docker not answering"],
    [app({}, { sendProblem: { code: "conflict", message: "" } }), "Can't be updated"],
  ];
  for (const [a, label] of cases) assert.equal(appStatus(a, up).label, label);
  assert.equal(appStatus(app({}), { connected: false }).kind, "unreachable");
});

test("isSettled is false while anything is still under way", () => {
  assert.equal(isSettled(app()), false);
  assert.equal(isSettled(app({ phase: "pulling" })), false);
  assert.equal(isSettled(app({ deploymentId: "dep_1" })), false);
  assert.equal(isSettled(app({}, { want: "stopped" })), false);
  assert.equal(isSettled(app({}, { want: "removed" })), false);
  assert.equal(isSettled(app({})), true);
  assert.equal(isSettled(app({ phase: "failed" })), true);
  assert.equal(isSettled(app({ phase: "stopped" }, { want: "stopped" })), true);
});

test("an app whose new version failed still serves the version it went back to", () => {
  assert.equal(isServing(app({ phase: "failed", wentBackTo: [old] })), true);
  assert.equal(isServing(app({ phase: "failed", wentBackTo: [{ ...old, ready: false }] })), false);
  assert.equal(isServing(app({ phase: "failed" })), false);
  assert.equal(isServing(app({ phase: "pulling" })), false);
  assert.equal(isServing(app({}, { want: "stopped" })), false);
});

test("containerStatus tells a finished run-once container from one that ended", () => {
  assert.equal(containerStatus({ name: "migrate", runOnce: true, status: "exited", ready: true, exitCode: 0 }).label, "Finished");
  assert.equal(containerStatus({ name: "web", status: "exited", ready: false, exitCode: 1 }).label, "Ended with code 1");
  assert.equal(containerStatus({ name: "web", status: "running", ready: false }).label, "Starting");
  assert.equal(containerStatus({ name: "web", status: "running", ready: true }).label, "Running");
});
