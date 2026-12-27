import assert from "node:assert/strict";
import { test } from "node:test";
import type { App, AppState, Deployment } from "../../api.ts";
import { addressesOf, changeablePorts, checkAddresses, servedAddresses, servesItsAddress, splitAddress, splitHost, toAddresses } from "./addresses.ts";

const at = (hostPort: number) => [{ name: "web", host: "192.0.2.1", hostPort }];
const deployment = (id: string, status: Deployment["status"], hostPort: number): Deployment => ({ id, appId: "app_1", version: "1", domains: at(hostPort), ports: [], status, hasPlan: true, createdAt: "2026-12-27T08:00:00Z" });
const app = (state: Partial<AppState>): App => ({
  id: "app_1",
  organizationId: "org_1",
  serverId: "srv_1",
  name: "Git",
  template: "git",
  domains: at(22),
  ports: [
    { name: "ssh", protocol: "tcp", hostPort: 2222 },
    { name: "sync", protocol: "udp", hostPort: 9999 },
  ],
  want: "running",
  deploymentId: "dep_3",
  state: { deploymentId: "dep_3", phase: "running", containers: [], ...state },
  createdAt: "2026-12-27T08:00:00Z",
  updatedAt: "2026-12-27T08:00:00Z",
});
const history = [deployment("dep_3", "in_progress", 22), deployment("dep_2", "failed", 23), deployment("dep_1", "succeeded", 3000)];
const up = { name: "web", status: "healthy", ready: true } as const;

test("a live app is reached at its own address", () => {
  assert.equal(servesItsAddress(app({})), true);
  assert.deepEqual(servedAddresses(app({}), history).domains, at(22));
});

test("an app that went back is reached where its last good version was", () => {
  const back = app({ phase: "failed", wentBackTo: [up] });
  assert.equal(servesItsAddress(back), false);
  assert.deepEqual(servedAddresses(back, history).domains, at(3000));
});

test("until a new address is live, the version before it is reached at its own", () => {
  const moving = app({ deploymentId: "dep_1" });
  assert.equal(servesItsAddress(moving), false);
  assert.deepEqual(servedAddresses(moving, history).domains, at(3000));
});

test("a fixed port can't be changed", () => {
  const ports = changeablePorts(app({}), { template: { domains: [], ports: [{ name: "sync", service: "web", port: 9999, protocol: "udp", fixed: true }] } });
  assert.deepEqual(ports.map((p) => p.name), ["ssh"]);
});

test("addresses go into the form and back unchanged", () => {
  const git = app({});
  const values = addressesOf(git);
  assert.deepEqual(checkAddresses(git, values), {});
  assert.deepEqual(toAddresses(git, values), { domains: git.domains, ports: git.ports });
});

test("an address needs a host and ports that exist", () => {
  const git = app({});
  const wrong = { ...addressesOf(git), "domains.web.host": " ", "domains.web.hostPort": "", "ports.ssh.hostPort": "70000" };
  assert.deepEqual(Object.keys(checkAddresses(git, wrong)), ["domains.web.host", "domains.web.hostPort", "ports.ssh.hostPort"]);
});

test("splitAddress takes a pasted address apart", () => {
  const cases: [string, string, string | undefined][] = [
    ["192.168.2.2", "192.168.2.2", undefined],
    [" http://NAS.local:9000/ ", "nas.local", "9000"],
    ["https://stats.example.com", "stats.example.com", undefined],
    ["nas.local:9000/login?x=1", "nas.local", "9000"],
    ["http://[fd00::2]:3001", "fd00::2", "3001"],
    ["fd00::2", "fd00::2", undefined],
    ["", "", undefined],
    ["two words", "two words", undefined],
  ];
  for (const [typed, host, port] of cases) assert.deepEqual(splitAddress(typed), { host, port }, typed);
});

test("splitHost changes only a host that was typed, and its port only when one came with it", () => {
  const web = { name: "web" };
  assert.deepEqual(splitHost(web, {}), {});
  assert.deepEqual(splitHost(web, { "domains.web.host": " " }), {});
  assert.deepEqual(splitHost(web, { "domains.web.host": "NAS.local" }), { "domains.web.host": "nas.local" });
  assert.deepEqual(splitHost(web, { "domains.web.host": "http://nas.local:9000" }), { "domains.web.host": "nas.local", "domains.web.hostPort": "9000" });
});
