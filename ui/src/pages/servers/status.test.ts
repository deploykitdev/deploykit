import assert from "node:assert/strict";
import { test } from "node:test";
import type { Server } from "../../api.ts";
import { awaitingAgent, inProgress, serverNote, serverStatus } from "./status.ts";

const created = "2026-12-21T12:00:00.000Z";
const at = (minutes: number) => new Date(Date.parse(created) + minutes * 60_000);

const server: Server = {
  id: "srv_01mabt5jjjev4rjy9xrjq2nbqg",
  organizationId: "org_01mabt5jfdech9m6nvhttyyg1b",
  connectionId: "conn_01mabt5jjjev4rjy9xrjq2nbqg",
  name: "web-1",
  region: "fsn1",
  size: "cx23",
  status: "creating",
  connected: false,
  attempts: 0,
  securityUpdates: true,
  createdAt: created,
  updatedAt: created,
};

test("a server's note says what is wrong, or nothing", () => {
  const now = at(1);
  assert.equal(serverNote(server, now), undefined);
  assert.equal(serverNote({ ...server, attempts: 1 }, now), "1 attempt failed. Trying again.");
  assert.equal(serverNote({ ...server, attempts: 3 }, now), "3 attempts failed. Trying again.");
  assert.equal(serverNote({ ...server, status: "failed", problem: { code: "invalid", message: "Hetzner refused this token." } }, now), "Hetzner refused this token.");
  assert.equal(serverNote({ ...server, status: "running" }, at(6)), "No agent within 5 minutes of creating it.");
  assert.equal(serverNote({ ...server, status: "ready" }, now), "deploykit keeps trying to reach its agent.");
  assert.equal(serverNote({ ...server, status: "ready", connected: true }, now), undefined);
  assert.equal(serverNote({ ...server, status: "ready", connected: true, agentVersion: "1.3.2", failedAgentVersion: "1.4.0" }, now), "Its agent couldn't be upgraded to 1.4.0.");
  const noDocker = { item: "docker" as const, want: "on" as const, state: "failed" as const, since: created };
  assert.equal(serverNote({ ...server, status: "ready", connected: true, baseline: [noDocker] }, now), "Couldn't keep Docker running");
});

test("only a ready server with its agent connected is healthy", () => {
  const kind = (s: Partial<Server>, minutes = 1) => serverStatus({ ...server, ...s }, at(minutes)).kind;
  assert.equal(kind({ status: "ready", connected: true }), "healthy");
  assert.equal(kind({ status: "ready", connected: false }), "unreachable");
  const docker = { item: "docker" as const, want: "on" as const, since: created };
  assert.equal(kind({ status: "ready", connected: true, baseline: [{ ...docker, state: "fixing" }] }), "healthy");
  assert.equal(kind({ status: "ready", connected: true, baseline: [{ ...docker, state: "failed" }] }), "warning");
  assert.equal(kind({ status: "ready", connected: false, baseline: [{ ...docker, state: "failed" }] }), "unreachable");
  assert.equal(kind({ status: "running" }), "running");
  assert.equal(kind({ status: "running" }, 6), "warning");
  assert.equal(kind({ status: "running", connectionId: undefined }, 60), "queued");
  assert.equal(serverStatus({ ...server, status: "running" }, at(6)).label, "Agent not connected");
});

test("awaitingAgent", () => {
  assert.equal(awaitingAgent({ status: "running", connected: false }), true);
  assert.equal(awaitingAgent({ status: "ready", connected: false }), true);
  assert.equal(awaitingAgent({ status: "ready", connected: true }), false);
  assert.equal(awaitingAgent({ status: "creating", connected: false }), false);
});

test("creating, starting and deleting are still in progress", () => {
  assert.deepEqual((["creating", "starting", "running", "ready", "failed", "deleting"] as const).filter(inProgress), ["creating", "starting", "deleting"]);
});
