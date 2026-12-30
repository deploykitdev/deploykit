import assert from "node:assert/strict";
import { test } from "node:test";
import type { Connection, Provider } from "../../api.ts";
import { limits } from "../../limits.gen.ts";
import { checkConnectionName, checkCredentials } from "./checks.ts";
import { fieldCopy, providerCopy, serverMakers } from "./providers.ts";

test("a connection's name needs more than spaces and fits the limit in characters", () => {
  assert.deepEqual(checkConnectionName("Hetzner"), {});
  assert.deepEqual(checkConnectionName("  "), { name: "Enter a name." });
  assert.deepEqual(checkConnectionName("é".repeat(limits.connectionNameMax)), {});
  assert.deepEqual(checkConnectionName("a".repeat(limits.connectionNameMax + 1)), { name: `Use at most ${limits.connectionNameMax} characters.` });
});

test("every credential a provider asks for is filled in, by its key in errors", () => {
  const fields = [
    { key: "token", secret: true },
    { key: "project", secret: false },
  ];
  assert.deepEqual(checkCredentials(fields, { token: "abc", project: "p" }), {});
  assert.deepEqual(checkCredentials(fields, { token: " " }), { "credentials.token": "Enter a value.", "credentials.project": "Enter a value." });
  assert.deepEqual(checkCredentials([], {}), {});
});

test("a provider or field the dashboard has no words for falls back to its key", () => {
  assert.equal(fieldCopy("hetzner", { key: "token", secret: true }).label, "API token");
  assert.deepEqual(fieldCopy("hetzner", { key: "region", secret: false }), { label: "region" });
  assert.deepEqual(fieldCopy("vultr", { key: "api_key", secret: true }), { label: "api_key" });
  assert.equal(providerCopy("vultr").about, undefined);
  assert.equal(providerCopy("constructor").about, undefined);
});

test("servers are made through connections whose provider makes servers", () => {
  const providers: Provider[] = [
    { name: "hetzner", title: "Hetzner", capabilities: ["servers"], fields: [] },
    { name: "dns", title: "DNS", capabilities: [], fields: [] },
  ];
  const connections = ["hetzner", "dns", "gone"].map((provider): Connection => ({ id: `conn_${provider}`, organizationId: "org_1", provider, name: provider, createdAt: "", updatedAt: "" }));
  assert.deepEqual(serverMakers(connections, providers).map((c) => c.provider), ["hetzner"]);
});
