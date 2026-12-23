import assert from "node:assert/strict";
import { test } from "node:test";
import { checkOrganizationName } from "./checks.ts";

test("an organization's name needs more than spaces", () => {
  assert.deepEqual(checkOrganizationName("Northwind"), {});
  assert.deepEqual(checkOrganizationName("  "), { name: "Enter a name." });
});
