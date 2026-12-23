import assert from "node:assert/strict";
import { test } from "node:test";
import { isWebLink } from "./webLink.ts";

test("isWebLink", () => {
  for (const href of ["https://example.com", "http://example.com/a"]) assert.ok(isWebLink(href), href);
  for (const href of ["javascript:alert(1)", "JavaScript:alert(1)", " javascript:alert(1)", "data:text/html,x", "/account", "README.md", ""]) assert.ok(!isWebLink(href), href);
});
