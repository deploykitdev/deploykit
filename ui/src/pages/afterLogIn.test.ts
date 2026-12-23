import assert from "node:assert/strict";
import { test } from "node:test";
import { afterLogIn, devicePath, logInForDevice } from "./afterLogIn.ts";

test("logging in for a device returns to it", () => {
  const returnsTo = (code: string) => afterLogIn(new URL(logInForDevice(code), "https://deploykit.example.com").searchParams);
  assert.equal(returnsTo(""), devicePath);
  assert.equal(returnsTo("WDJB-MJHT"), "/device?code=WDJB-MJHT");
  assert.equal(returnsTo("x&next=//evil.example#"), "/device?code=x%26next%3D%2F%2Fevil.example%23");
});

test("logging in never leads anywhere the address names", () => {
  for (const next of ["https://evil.example", "//evil.example"]) {
    assert.equal(afterLogIn(new URLSearchParams({ next })), "/");
  }
  assert.equal(afterLogIn(new URLSearchParams()), "/");
});
