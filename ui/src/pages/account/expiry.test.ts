import assert from "node:assert/strict";
import { test } from "node:test";
import { expiryDate, tokenState } from "./expiry.ts";

test("an expiry counts from now, and no expiry has no date", () => {
  const now = new Date(2026, 11, 21, 12, 58);
  assert.deepEqual(expiryDate("30d", now), new Date(2027, 0, 20, 12, 58));
  assert.deepEqual(expiryDate("90d", now), new Date(2027, 2, 21, 12, 58));
  assert.deepEqual(expiryDate("1y", now), new Date(2027, 11, 21, 12, 58));
  assert.equal(expiryDate("never", now), undefined);
});

test("a token is called out in its last 14 days, and expired from its expiry on", () => {
  const now = new Date("2026-12-21T12:00:00Z");
  const at = (days: number) => ({ expiresAt: new Date(now.getTime() + days * 86_400_000).toISOString() });
  assert.equal(tokenState({}, now), "fine");
  assert.equal(tokenState(at(14), now), "fine");
  assert.equal(tokenState(at(13.9), now), "soon");
  assert.equal(tokenState(at(0.001), now), "soon");
  assert.equal(tokenState(at(0), now), "expired");
  assert.equal(tokenState(at(-3), now), "expired");
});
