import assert from "node:assert/strict";
import { test } from "node:test";
import { afterLogIn, devicePath, logInForDevice } from "./afterLogIn.ts";

test("logging in for a device returns to it", () => {
  assert.equal(afterLogIn(new URL(logInForDevice, "https://deploykit.example.com").searchParams), devicePath);
});

test("logging in never leads anywhere the address names", () => {
  for (const next of ["https://evil.example", "//evil.example"]) {
    assert.equal(afterLogIn(new URLSearchParams({ next })), "/");
  }
  assert.equal(afterLogIn(new URLSearchParams()), "/");
});
