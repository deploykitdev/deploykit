import assert from "node:assert/strict";
import { test } from "node:test";
import type { SSHKey } from "../../api.ts";
import { isRebooting, listsAreOld, logLines, peoplesKeys, rebootTimeoutMs, restartsApps, securityFirst, troubles } from "./upkeep.ts";

const key = (fingerprint: string, rest: Partial<SSHKey> = {}): SSHKey => ({ type: "ssh-ed25519", fingerprint, oneCommand: false, deploykit: false, ...rest });

test("security updates come first, each group by name", () => {
  const packages = [
    { name: "vim", available: "2", security: false },
    { name: "openssl", available: "2", security: true },
    { name: "curl", available: "2", security: true },
    { name: "bash", available: "2", security: false },
  ];
  assert.deepEqual(
    securityFirst(packages).map((p) => p.name),
    ["curl", "openssl", "bash", "vim"],
  );
});

test("a person's key counts once, and deploykit's own or a cloud image's never", () => {
  const logins = [
    { user: "root", password: false, keys: [key("a", { oneCommand: true }), key("b", { deploykit: true })] },
    { user: "ubuntu", password: false, keys: [key("a"), key("c")] },
    { user: "jo", password: false, keys: [key("a")] },
  ];
  assert.equal(peoplesKeys(logins), 2);
});

test("apps restart with Docker's own package, not with Ubuntu's or containerd's", () => {
  const update = (name: string, installed?: string) => [{ name, installed, available: "29", security: false }];
  assert.equal(restartsApps(update("docker-ce", "28")), true);
  assert.equal(restartsApps([...update("vim", "1"), ...update("docker-ce", "28"), ...update("curl", "1")]), true);
  assert.equal(restartsApps(update("docker-ce")), false);
  assert.equal(restartsApps(update("docker.io", "28")), false);
  assert.equal(restartsApps(update("containerd.io", "28")), false);
});

test("logLines keeps what a terminal would show", () => {
  assert.deepEqual(logLines(""), []);
  assert.deepEqual(
    logLines("(Reading database ... \r(Reading database ... 5%\r(Reading database ... 100%\r\nW: old key\n\nE: broken").map((l) => [l.text, l.tone]),
    [
      ["(Reading database ... 100%", undefined],
      ["W: old key", "warning"],
      ["", undefined],
      ["E: broken", "error"],
    ],
  );
});

test("a reboot lasts until a new session, or until it has taken too long", () => {
  const reboot = { askedAt: 0, session: "12:00" };
  assert.equal(isRebooting(null, { connected: false }, 1), false);
  assert.equal(isRebooting(reboot, { connected: true, connectedAt: "12:00" }, 1), true);
  assert.equal(isRebooting(reboot, { connected: false, connectedAt: "12:00" }, 1), true);
  assert.equal(isRebooting(reboot, { connected: true, connectedAt: "12:05" }, 1), false);
  assert.equal(isRebooting(reboot, { connected: false }, rebootTimeoutMs + 1), false);
});

test("no list, or a week-old one, can't say that a server is up to date", () => {
  const now = new Date("2026-12-25T12:00:00Z");
  assert.equal(listsAreOld(undefined, now), true);
  assert.equal(listsAreOld("2026-12-17T12:00:00Z", now), true);
  assert.equal(listsAreOld("2026-12-19T12:00:00Z", now), false);
});

test("an install that went through still counts what apt complained about", () => {
  assert.equal(troubles(logLines("Hit:1 noble\nE: no Release file\nW: old key\n0 upgraded\n")), 2);
});
