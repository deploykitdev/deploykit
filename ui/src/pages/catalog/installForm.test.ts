import assert from "node:assert/strict";
import { test } from "node:test";
import type { App, Server, ServerMetrics, Template } from "../../api.ts";
import { limits } from "../../limits.gen.ts";
import { checkAnswer, checkAppName, checkInstall, defaultServer, fillIn, installKeys, installNote, serverRooms, toInstall } from "./installForm.ts";

const GB = 2 ** 30;

const server = (id: string, status: Server["status"] = "ready", extra: Partial<Server> = {}): Server => ({
  id,
  organizationId: "org_1",
  name: id,
  status,
  connected: status === "ready",
  securityUpdates: true,
  attempts: 0,
  createdAt: "",
  updatedAt: "",
  ...extra,
});

const docker = (state: "ok" | "fixing" | "waiting" | "failed" | "unsupported"): Partial<Server> => ({ baseline: [{ item: "docker", want: "on", state, since: "" }] });

const reading = (total: number, used: number) => ({ memoryTotal: total * GB, memoryUsed: used * GB }) as ServerMetrics;

const installed = (name: string, serverId: string, addresses: Partial<Pick<App, "domains" | "ports" | "want">> = {}): App => ({
  id: `app_${name}`,
  organizationId: "org_1",
  serverId,
  name,
  template: "other",
  domains: [],
  ports: [],
  want: "running",
  deploymentId: "dep_1",
  createdAt: "",
  updatedAt: "",
  ...addresses,
});

const app: Template = {
  slug: "gitea",
  name: "Gitea",
  tagline: "",
  category: "code",
  categoryTitle: "Code",
  version: "1.0.0",
  license: "MIT",
  logoUrl: "",
  recommendedMemory: GB,
  links: { source: "" },
  readme: "",
  services: [],
  domains: [
    { name: "web", service: "web", port: 3000 },
    { name: "admin", service: "web", port: 80 },
  ],
  ports: [
    { name: "ssh", service: "web", port: 22, protocol: "tcp", prefer: 2222 },
    { name: "media", service: "web", port: 10000, protocol: "udp", fixed: true },
  ],
  variables: [
    { name: "SECRET", generate: { kind: "base64" } },
    { name: "EMAIL", ask: { label: "Your email address", type: "email" } },
    { name: "MODE", ask: { label: "Who can register", type: "text", default: "invite_only" } },
    { name: "SMTP_HOST", ask: { label: "Host", type: "text", group: "Email", optional: true } },
  ],
};

const home = server("srv_home", "ready", { ipv4: "192.168.2.2", ipv6: "fd00::2", sshPort: 22 });

test("serverRooms puts the most free memory first, then servers with no reading, then those that can't run apps", () => {
  const rooms = serverRooms([server("new", "running"), server("small"), server("quiet"), server("big")], {
    small: reading(4, 3),
    big: reading(16, 4),
  });
  assert.deepEqual(
    rooms.map((r) => r.server.id),
    ["big", "small", "quiet", "new"],
  );
  assert.equal(rooms[0].free, 12 * GB);
  assert.equal(rooms[2].free, undefined);
});

test("defaultServer prefers a server that can start an app now, and takes any that will", () => {
  const best = (...servers: Server[]) => defaultServer(serverRooms(servers, {}))?.id;
  assert.equal(best(server("new", "running"), server("a")), "a");
  assert.equal(best(server("away", "ready", { connected: false }), server("broken", "ready", docker("failed")), server("a")), "a");
  assert.equal(best(server("away", "ready", { connected: false })), "away");
  assert.equal(best(server("new", "creating")), undefined);
});

test("installNote says what keeps a server from starting an app now", () => {
  const note = (s: Server) => installNote(s, new Date())?.label;
  assert.equal(note(server("a", "ready", docker("ok"))), undefined);
  assert.equal(note(server("a")), undefined);
  assert.equal(note(server("a", "ready", docker("fixing"))), "Setting up Docker");
  assert.equal(note(server("a", "ready", docker("waiting"))), "Setting up Docker");
  assert.equal(note(server("a", "ready", docker("failed"))), "Docker failed");
  assert.equal(note(server("a", "ready", docker("unsupported"))), "Can't set up Docker");
  assert.equal(note(server("a", "ready", { connected: false, ...docker("failed") })), "Disconnected");
});

test("fillIn starts from the server's address, the app's own ports and the defaults", () => {
  assert.deepEqual(fillIn(app, home, [], {}), {
    serverId: "srv_home",
    name: "Gitea",
    "domains.web.host": "192.168.2.2",
    "domains.web.hostPort": "3000",
    "domains.admin.host": "192.168.2.2",
    "domains.admin.hostPort": "8080",
    "ports.ssh.hostPort": "2222",
    "ports.media.hostPort": "10000",
    "answers.EMAIL": "",
    "answers.MODE": "invite_only",
    "answers.SMTP_HOST": "",
  });
});

test("fillIn falls back to IPv6, then to nothing", () => {
  assert.equal(fillIn(app, { ...home, ipv4: undefined }, [], {})["domains.web.host"], "fd00::2");
  assert.equal(fillIn(app, server("bare"), [], {})["domains.web.host"], "");
});

test("fillIn skips ports in use on the server, by protocol, and only there", () => {
  const apps = [
    installed("One", home.id, { domains: [{ name: "web", host: "192.168.2.2", hostPort: 3000 }], want: "removed" }),
    installed("Two", home.id, { ports: [{ name: "a", protocol: "tcp", hostPort: 3001 }, { name: "b", protocol: "udp", hostPort: 8080 }] }),
    installed("Three", "srv_other", { domains: [{ name: "web", host: "x", hostPort: 2222 }] }),
  ];
  const values = fillIn(app, { ...home, sshPort: 3002, listenPort: 3003 }, apps, {});
  assert.equal(values["domains.web.hostPort"], "3004");
  assert.equal(values["domains.admin.hostPort"], "8080");
  assert.equal(values["ports.ssh.hostPort"], "2222");
});

test("fillIn keeps the app's own ports apart, also from one typed after it", () => {
  const twice: Template = { ...app, domains: app.domains!.map((d) => ({ ...d, port: 80 })), ports: [{ name: "game", service: "web", port: 8081, protocol: "tcp", fixed: true }] };
  const values = fillIn(twice, home, [], {});
  assert.equal(values["domains.web.hostPort"], "8080");
  assert.equal(values["domains.admin.hostPort"], "8082");
  assert.equal(fillIn(twice, home, [], { "domains.admin.hostPort": "8080" })["domains.web.hostPort"], "8082");
});

test("fillIn never replaces what was typed, even when it was emptied", () => {
  const typed = { name: "", "domains.web.host": "git.local", "domains.web.hostPort": "9000", "answers.MODE": "" };
  const values = fillIn(app, home, [], typed);
  for (const [key, value] of Object.entries(typed)) assert.equal(values[key], value, key);
});

test("fillIn numbers a name that is taken", () => {
  assert.equal(fillIn(app, home, [installed("Gitea", "srv_other")], {}).name, "Gitea 2");
  assert.equal(fillIn(app, home, [installed("Gitea", home.id), installed("Gitea 2", home.id)], {}).name, "Gitea 3");
});

test("checkAppName allows any text the API does", () => {
  assert.equal(checkAppName("Uptime Kuma 2"), undefined);
  assert.equal(checkAppName("é".repeat(limits.appNameMax)), undefined);
  assert.equal(checkAppName("  "), "Enter a name.");
  assert.equal(checkAppName("é".repeat(limits.appNameMax + 1)), "Use at most 100 characters.");
});

test("checkAnswer", () => {
  assert.equal(checkAnswer({ type: "text" }, ""), "Fill this in.");
  assert.equal(checkAnswer({ type: "text", options: [{ value: "true", label: "I accept" }] }, ""), "Choose one of the options.");
  assert.equal(checkAnswer({ type: "text", optional: true }, ""), undefined);
  assert.equal(checkAnswer({ type: "text", default: "invite_only" }, ""), undefined);
  assert.equal(checkAnswer({ type: "email" }, "marta@localhost"), undefined);
  assert.equal(checkAnswer({ type: "email" }, "marta"), "Enter an email address, such as you@example.com.");
  assert.equal(checkAnswer({ type: "email" }, "marta@"), "Enter an email address, such as you@example.com.");
  assert.equal(checkAnswer({ type: "number" }, "-5.5"), undefined);
  assert.equal(checkAnswer({ type: "number" }, "five"), "Enter a number.");
});

test("checkInstall reports every problem at once, under the API's keys", () => {
  const errors = checkInstall(app, fillIn(app, undefined, [], { name: "", "domains.web.hostPort": "70000", "ports.ssh.hostPort": "" }));
  assert.deepEqual(errors, {
    serverId: "Choose a server.",
    name: "Enter a name.",
    "domains.web.host": "Enter the address people open.",
    "domains.web.hostPort": "Use a port from 1 to 65535.",
    "domains.admin.host": "Enter the address people open.",
    "ports.ssh.hostPort": "Enter a port.",
    "answers.EMAIL": "Fill this in.",
  });
  for (const key of Object.keys(errors)) assert.ok(installKeys(app).includes(key), key);
  assert.deepEqual(checkInstall(app, fillIn(app, home, [], { "answers.EMAIL": "marta@example.com" })), {});
});

test("toInstall sends every address and only the answers given", () => {
  assert.deepEqual(toInstall(app, fillIn(app, home, [], { name: " Code ", "answers.EMAIL": "marta@example.com" })), {
    serverId: "srv_home",
    template: "gitea",
    name: "Code",
    domains: [
      { name: "web", host: "192.168.2.2", hostPort: 3000 },
      { name: "admin", host: "192.168.2.2", hostPort: 8080 },
    ],
    ports: [
      { name: "ssh", protocol: "tcp", hostPort: 2222 },
      { name: "media", protocol: "udp", hostPort: 10000 },
    ],
    answers: { EMAIL: "marta@example.com", MODE: "invite_only" },
  });
});
