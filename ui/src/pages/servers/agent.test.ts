import assert from "node:assert/strict";
import { test } from "node:test";
import type { Server } from "../../api.ts";
import { agentOverdueSinceCreation, brought, canUpgrade, carrierRows, enrolled, forgetting, offersInstall, olderVersion, semver, uninstallCommand, upgradeFailed } from "./agent.ts";

const created = "2026-12-21T12:00:00.000Z";
const at = (minutes: number) => new Date(Date.parse(created) + minutes * 60_000);

const server: Server = {
  id: "srv_01mabt5jjjev4rjy9xrjq2nbqg",
  organizationId: "org_01mabt5jfdech9m6nvhttyyg1b",
  connectionId: "conn_01mabt5jjjev4rjy9xrjq2nbqg",
  name: "web-1",
  region: "fsn1",
  size: "cx23",
  status: "running",
  connected: false,
  attempts: 0,
  securityUpdates: true,
  createdAt: created,
  updatedAt: created,
};

const own: Server = { ...server, connectionId: undefined, region: undefined, size: undefined };

test("brought and enrolled", () => {
  assert.equal(brought(server), false);
  assert.equal(brought(own), true);
  assert.equal(enrolled(server), false);
  assert.equal(enrolled({ ...server, status: "ready" }), true);
});

test("a provider's server running without its agent for over 5 minutes is overdue", () => {
  assert.equal(agentOverdueSinceCreation(server, at(4)), false);
  assert.equal(agentOverdueSinceCreation(server, at(5)), false);
  assert.equal(agentOverdueSinceCreation(server, at(5.1)), true);
  assert.equal(agentOverdueSinceCreation(own, at(60)), false);
  for (const status of ["creating", "starting", "ready", "failed", "deleting"] as const) {
    assert.equal(agentOverdueSinceCreation({ ...server, status }, at(60)), false, status);
  }
});

test("agentOverdueSinceCreation speaks early after a slow start, never late", () => {
  const startedLate = { ...server, updatedAt: at(4).toISOString() };
  assert.equal(agentOverdueSinceCreation(startedLate, at(5.1)), true);
});

test("offersInstall waits for cloud-init on a provider's server", () => {
  assert.equal(offersInstall(own, at(0)), true);
  assert.equal(offersInstall(server, at(4)), false);
  assert.equal(offersInstall(server, at(5.1)), true);
  for (const status of ["creating", "starting", "ready", "failed", "deleting"] as const) {
    assert.equal(offersInstall({ ...own, status }, at(60)), false, status);
    assert.equal(offersInstall({ ...server, status }, at(60)), false, status);
  }
});

test("forgetting is a brought server being deleted", () => {
  assert.equal(forgetting({ ...own, status: "deleting" }), true);
  assert.equal(forgetting({ ...server, status: "deleting" }), false);
  assert.equal(forgetting(own), false);
});

test("semver reads only plain versions", () => {
  assert.deepEqual(semver("1.2.3"), [1, 2, 3]);
  assert.deepEqual(semver("v0.10.0"), [0, 10, 0]);
  for (const v of [undefined, "", "dev", "1.2", "1.2.3-rc.1", "1.2.3+abc", "01.2.3", "v1.2.3-dirty", "1.2.3.4"]) {
    assert.equal(semver(v), null, String(v));
  }
});

test("olderVersion compares by number, and takes a build that isn't a release as older than any release", () => {
  assert.equal(olderVersion("1.2.3", "1.2.4"), true);
  assert.equal(olderVersion("1.9.0", "1.10.0"), true);
  assert.equal(olderVersion("0.9.9", "1.0.0"), true);
  assert.equal(olderVersion("v1.2.3", "1.2.3"), false);
  assert.equal(olderVersion("1.3.0", "1.2.9"), false);
  assert.equal(olderVersion("dev", "1.2.3"), true);
  assert.equal(olderVersion("1.2.3", "1.3.0-dev"), false);
  assert.equal(olderVersion("dev", "dev"), false);
  assert.equal(olderVersion(undefined, "1.2.3"), false);
});

test("canUpgrade offers only an upgrade, to a connected agent", () => {
  const release = { url: "", version: "1.4.0" };
  const ready: Server = { ...server, status: "ready", connected: true, agentVersion: "1.3.2" };
  assert.equal(canUpgrade(ready, release), true);
  assert.equal(canUpgrade({ ...ready, connected: false }, release), false);
  assert.equal(canUpgrade({ ...ready, agentVersion: "1.4.0" }, release), false);
  assert.equal(canUpgrade({ ...ready, agentVersion: "1.5.0" }, release), false);
  assert.equal(canUpgrade({ ...ready, agentVersion: undefined }, release), false);
  assert.equal(canUpgrade(ready, { url: "", version: "dev" }), false);
  assert.equal(canUpgrade(ready, undefined), false);
});

test("upgradeFailed holds until the agent runs the version that failed", () => {
  assert.equal(upgradeFailed({ agentVersion: "1.3.2" }), false);
  assert.equal(upgradeFailed({ agentVersion: "1.3.2", failedAgentVersion: "1.4.0" }), true);
  assert.equal(upgradeFailed({ agentVersion: "1.4.0", failedAgentVersion: "1.4.0" }), false);
  assert.equal(upgradeFailed({ agentVersion: "1.5.0", failedAgentVersion: "1.4.0" }), false);
});

test("carrierRows", () => {
  assert.deepEqual(carrierRows(own), [
    { carrier: "direct", state: "unknown", port: undefined },
    { carrier: "ssh", state: "off" },
    { carrier: "listen", state: "off" },
  ]);
  const problem = { code: "conflict" as const, message: "Port 8722 refused the connection." };
  assert.deepEqual(
    carrierRows({
      ...own,
      ipv4: "203.0.113.10",
      sshPort: 22,
      listenPort: 8722,
      connected: true,
      via: "ssh",
      carriers: [
        { carrier: "direct", available: true },
        { carrier: "listen", available: false, problem },
      ],
    }),
    [
      { carrier: "direct", state: "available", port: undefined },
      { carrier: "ssh", state: "in-use", port: 22 },
      { carrier: "listen", state: "unavailable", port: 8722, problem },
    ],
  );
  assert.equal(carrierRows({ ...own, ipv4: "203.0.113.10", sshPort: 22, via: "ssh", connected: false })[1].state, "unknown");
});

test("uninstallCommand", () => {
  assert.equal(uninstallCommand("", "https://deploykit.example.com"), "curl -fsSL https://deploykit.example.com/agent/v1/install.sh | sudo sh -s -- --uninstall");
  assert.equal(uninstallCommand("https://agents.example.com/", "http://localhost:5173"), "curl -fsSL https://agents.example.com/agent/v1/install.sh | sudo sh -s -- --uninstall");
});
