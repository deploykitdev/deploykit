import assert from "node:assert/strict";
import { test } from "node:test";
import type { App, AppState } from "../../api.ts";
import { hasProblem, matchesApp, nextPoll, problemReason, problemsFirst } from "./list.ts";

const up = { connected: true };
const away = { connected: false };

const app = (name: string, state?: Partial<AppState>, extra: Partial<App> = {}): App => ({
  id: `app_${name}`,
  organizationId: "org_1",
  serverId: "srv_1",
  name,
  template: "umami",
  domains: [{ name: "web", host: "192.168.2.2", hostPort: 3001 }],
  ports: [],
  want: "running",
  deploymentId: "dep_1",
  state: state && { deploymentId: "dep_1", phase: "running", containers: [], ...state },
  createdAt: "",
  updatedAt: "",
  ...extra,
});

const portTaken = { code: "port_taken", message: "Another program on the server uses one of the app's ports." } as const;
const tooOld = { code: "conflict", message: "The server's agent is too old to do this. Upgrade it first." } as const;

test("problems come first, the worst at the top, then names", () => {
  const apps = [
    app("umami", {}),
    app("Ghost", {}),
    app("n8n", { phase: "degraded" }),
    app("Gitea", { phase: "failed", problem: portTaken }),
    app("Outline", {}, { serverId: "srv_2" }),
    app("docs"),
  ];
  const sorted = problemsFirst(apps, (a) => (a.serverId === "srv_2" ? away : up));
  assert.deepEqual(
    sorted.map((a) => a.name),
    ["Outline", "Gitea", "n8n", "docs", "Ghost", "umami"],
  );
  assert.equal(apps[0].name, "umami");
});

test("only a problem has a reason", () => {
  assert.equal(problemReason(app("a", { phase: "failed", problem: portTaken }), up), portTaken.message);
  assert.equal(problemReason(app("a", {}, { sendProblem: tooOld }), up), tooOld.message);
  assert.equal(problemReason(app("a", {}), up), undefined);
  assert.equal(hasProblem(app("a", {}), up), false);
});

test("a server that is away is the only reason given", () => {
  const failed = app("a", { phase: "failed", problem: portTaken }, { sendProblem: tooOld });
  assert.equal(hasProblem(failed, away), true);
  assert.equal(problemReason(failed, away), undefined);
});

test("what the last deployment ran into isn't the new one's reason", () => {
  assert.equal(problemReason(app("a", { phase: "failed", problem: portTaken }, { deploymentId: "dep_2" }), up), undefined);
});

test("a removal its server can't be told about says why", () => {
  assert.equal(problemReason(app("a", {}, { want: "removed", sendProblem: tooOld }), up), tooOld.message);
});

test("search finds an app by every word of its name or address", () => {
  const kuma = app("Uptime Kuma", {});
  assert.equal(matchesApp(kuma, "kuma up"), true);
  assert.equal(matchesApp(kuma, "2.2:3001"), true);
  assert.equal(matchesApp(kuma, "kuma ghost"), false);
  assert.equal(matchesApp(kuma, ""), true);
});

test("apps are asked for more often while one is changing", () => {
  assert.ok(nextPoll([app("a", {}), app("b", { phase: "pulling" })]) < nextPoll([app("a", {})]));
  assert.equal(nextPoll([]), nextPoll([app("a", {})]));
});
