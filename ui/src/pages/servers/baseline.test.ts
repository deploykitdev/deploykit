import assert from "node:assert/strict";
import { test } from "node:test";
import type { BaselineReport, Server } from "../../api.ts";
import { baselineFailures, baselineRows, isSettingUp } from "./baseline.ts";

const now = new Date("2026-12-25T14:00:00Z");
const inMinutes = (minutes: number) => new Date(now.getTime() + minutes * 60_000).toISOString();

const report = (item: BaselineReport["item"], r: Partial<BaselineReport> = {}): BaselineReport => ({ item, want: "on", state: "ok", since: now.toISOString(), ...r });

type Kept = Pick<Server, "securityUpdates" | "baseline" | "connected">;
const kept = (baseline: BaselineReport[], s: Partial<Kept> = {}): Kept => ({ connected: true, securityUpdates: true, baseline, ...s });

test("the rows keep one order, and what the server hasn't got to yet waits", () => {
  const rows = (baseline: BaselineReport[]) => baselineRows(kept(baseline), now).map((r) => [r.item, r.status.label]);
  assert.deepEqual(rows([report("time_sync"), report("security_updates"), report("docker")]), [
    ["docker", "Running"],
    ["security_updates", "On"],
    ["time_sync", "On"],
  ]);
  assert.deepEqual(rows([report("docker", { state: "fixing" })]), [
    ["docker", "Setting up"],
    ["security_updates", "Waiting"],
    ["time_sync", "Waiting"],
  ]);
  assert.deepEqual(rows([]), []);
});

test("a row is settled once there is nothing left to do", () => {
  const settled = (state: BaselineReport["state"], want: BaselineReport["want"] = "on", connected = true) => baselineRows(kept([report("security_updates", { state, want })], { connected }), now)[1].settled;
  for (const state of ["ok", "not_needed", "unsupported"] as const) assert.equal(settled(state), true, state);
  for (const state of ["fixing", "waiting", "failed"] as const) assert.equal(settled(state), false, state);
  assert.equal(settled("ok", "off"), false, "the setting changed since");
  assert.equal(settled("ok", "off", false), false, "the setting changed while the server was away");
});

test("a server is being set up while any item is being fixed", () => {
  assert.equal(isSettingUp(kept([report("docker", { state: "fixing" }), report("time_sync")])), true);
  assert.equal(isSettingUp(kept([report("docker"), report("time_sync", { state: "failed" })])), false);
});

test("a server that can't do something has no setting for it", () => {
  const supported = baselineRows(kept([report("docker"), report("security_updates", { state: "unsupported" })]), now).map((r) => r.supported);
  assert.deepEqual(supported, [true, false, true]);
});

test("a report from before the setting changed shows as changing", () => {
  const before = kept([report("security_updates", { state: "failed", problem: { code: "no_space", message: "The server's disk is full." } })], { securityUpdates: false });
  const label = (s: Kept) => baselineRows(s, now).find((r) => r.item === "security_updates")?.status.label;
  assert.equal(label(before), "Turning off");
  assert.equal(label({ ...before, connected: false }), "Waiting");
  assert.deepEqual(baselineFailures(before), []);
  assert.equal(isSettingUp(before), true);
  assert.equal(isSettingUp({ ...before, connected: false }), false);
});

test("a failure says why, and when deploykit tries again", () => {
  const failed = (nextAttemptAt?: string) =>
    baselineRows(kept([report("docker", { state: "failed", problem: { code: "no_space", message: "The server's disk is full." }, output: "E: full", nextAttemptAt })]), now)[0];
  assert.equal(failed(inMinutes(5)).notes[0], "The server's disk is full.");
  assert.match(failed(inMinutes(5)).notes[1], /^deploykit tries again at \d\d:\d\d\.$/);
  assert.equal(failed(inMinutes(-1)).notes[1], "deploykit keeps trying.");
  assert.equal(failed().output, "E: full");
});

test("baselineFailures", () => {
  assert.deepEqual(baselineFailures(kept([report("docker"), report("time_sync", { state: "unsupported" })])), []);
  assert.deepEqual(baselineFailures(kept([report("docker", { state: "failed" }), report("time_sync", { state: "failed" })])), ["Couldn't keep Docker running", "Couldn't turn on time sync"]);
  assert.deepEqual(baselineFailures(kept([report("security_updates", { want: "off", state: "failed" })], { securityUpdates: false })), ["Couldn't turn off security updates"]);
  assert.deepEqual(baselineFailures({ connected: true, securityUpdates: true }), []);
});
