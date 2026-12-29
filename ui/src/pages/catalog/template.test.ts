import assert from "node:assert/strict";
import { test } from "node:test";
import type { TemplateSummary } from "../../api.ts";
import { asked, catalogSearch, databaseTitles, lastingServices, licenseName, matchesSearch } from "./template.ts";

const template: TemplateSummary = {
  slug: "plausible",
  name: "Plausible",
  tagline: "Simple, privacy-friendly website analytics.",
  category: "analytics",
  version: "3.2.2",
  license: "AGPL-3.0",
  logoUrl: "",
  recommendedMemory: 2 * 2 ** 30,
  domains: [{ name: "web", service: "plausible", port: 8000 }],
  needs: [{ name: "db", engine: "postgres", version: "16", about: "Accounts and goals" }],
  services: [
    { name: "plausible", image: "ghcr.io/plausible/community-edition:v3.2.2", about: "The dashboard" },
    { name: "events", kind: "clickhouse", image: "clickhouse:24.12" },
    { name: "cache", kind: "redis", image: "redis:8" },
    { name: "queue", image: "plausible:3.2.2" },
    { name: "migrate", image: "plausible:3.2.2", runOnce: true },
  ],
};

test("lastingServices leaves out services that run once and adds needed databases", () => {
  assert.deepEqual(lastingServices(template), [
    { name: "plausible", machineNamed: true, standing: "public", role: "Opens in the browser", about: "The dashboard", image: "community-edition:v3.2.2" },
    { name: "events", machineNamed: true, standing: "database", role: "ClickHouse", about: undefined, image: "clickhouse:24.12" },
    { name: "cache", machineNamed: true, standing: "internal", role: "Redis", about: undefined, image: "redis:8" },
    { name: "queue", machineNamed: true, standing: "internal", role: "Internal", about: undefined, image: "plausible:3.2.2" },
    { name: "PostgreSQL 16", machineNamed: false, standing: "database", role: "Set up by deploykit", about: "Accounts and goals" },
  ]);
});

test("databaseTitles names each database once, needed ones first", () => {
  assert.deepEqual(databaseTitles(template), ["PostgreSQL", "ClickHouse", "Redis"]);
  assert.deepEqual(databaseTitles({ ...template, needs: [{ name: "db", engine: "postgres", version: "16" }], services: [{ name: "pg", kind: "postgres", image: "postgres:16" }] }), ["PostgreSQL"]);
  assert.deepEqual(databaseTitles({ ...template, needs: undefined, services: [{ name: "web", image: "web:1" }] }), []);
});

test("catalogSearch keeps the category and the search together", () => {
  assert.equal(catalogSearch("", ""), "");
  assert.equal(catalogSearch("analytics", ""), "?category=analytics");
  assert.equal(catalogSearch("analytics", "web site"), "?category=analytics&q=web+site");
});

test("licenseName", () => {
  assert.equal(licenseName("AGPL-3.0"), "AGPL-3.0");
  assert.equal(licenseName("LicenseRef-Sustainable-Use"), "Sustainable Use License");
});

test("matchesSearch takes the words in any order", () => {
  assert.ok(matchesSearch(template, "Analytics", "WEBSITE plaus"));
  assert.ok(matchesSearch(template, "Analytics", ""));
  assert.ok(!matchesSearch(template, "Analytics", "plausible wiki"));
});

test("asked folds grouped questions, and a group is optional only if all of it is", () => {
  const got = asked({
    variables: [
      { name: "A", generate: { kind: "hex" } },
      { name: "B", from: "domains.web.url" },
      { name: "C", ask: { label: "Who can register", type: "text" } },
      { name: "D", ask: { label: "Server", type: "text", group: "Email", optional: true } },
      { name: "E", ask: { label: "Port", type: "number", group: "Email" } },
      { name: "F", ask: { label: "Bucket", type: "text", group: "Storage", optional: true } },
      { name: "G", ask: { label: "Region", type: "text", group: "Storage", optional: true } },
    ],
  });
  assert.equal(got.secrets, 1);
  assert.deepEqual(got.questions.map((q) => q.label), ["Who can register"]);
  assert.deepEqual(got.groups, [
    { title: "Email", count: 2, optional: false },
    { title: "Storage", count: 2, optional: true },
  ]);
});
