import assert from "node:assert/strict";
import { test } from "node:test";
import type { PeerState } from "../../api.ts";
import { knowsEveryPeer, networkRows } from "./network.ts";

const servers = [
  { id: "srv_1", name: "web-1" },
  { id: "srv_2", name: "db-1" },
  { id: "srv_3", name: "api-1" },
];
const network = (...peers: [string, PeerState][]) => ({ peers: peers.map(([serverId, state]) => ({ serverId, state, since: "" })) });

test("networkRows puts what isn't connected first, then sorts by name", () => {
  const rows = networkRows(network(["srv_1", "connected"], ["srv_2", "connecting"], ["srv_3", "connected"]), servers).map((r) => [r.name, r.status.label]);
  assert.deepEqual(rows, [
    ["db-1", "Connecting"],
    ["api-1", "Connected"],
    ["web-1", "Connected"],
  ]);
  assert.equal(networkRows(network(["srv_1", "unreachable"]), servers)[0].status.kind, "unreachable");
});

test("networkRows leaves out a server that is gone", () => {
  assert.deepEqual(networkRows(network(["srv_9", "unreachable"]), servers), []);
  assert.deepEqual(networkRows(undefined, servers), []);
});

test("knowsEveryPeer", () => {
  assert.equal(knowsEveryPeer(network(["srv_1", "connected"]), servers), true);
  assert.equal(knowsEveryPeer(network(["srv_1", "connected"], ["srv_9", "connecting"]), servers), false);
  assert.equal(knowsEveryPeer(undefined, []), true);
});
