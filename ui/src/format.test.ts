import assert from "node:assert/strict";
import { test } from "node:test";

process.env.TZ = "Europe/Berlin";
const { formatDuration, formatFull, formatWhen } = await import("./format.ts");

test("a moment is as short as it can be", () => {
  const now = new Date(2026, 11, 16, 13, 4);
  const cases: [Date, string][] = [
    [new Date(2026, 11, 16, 0, 0), "00:00"],
    [new Date(2026, 11, 15, 23, 59), "Yesterday 23:59"],
    [new Date(2026, 11, 14, 17, 20), "Mon 17:20"],
    [new Date(2026, 11, 10, 9, 5), "Thu 09:05"],
    [new Date(2026, 11, 9, 9, 5), "9 Dec"],
    [new Date(2026, 11, 17, 9, 5), "17 Dec"],
    [new Date(2025, 2, 2, 9, 5), "2 Mar 2025"],
    [new Date(2027, 2, 2, 9, 5), "2 Mar 2027"],
  ];
  for (const [d, want] of cases) assert.equal(formatWhen(d, now), want);
});

test("the day before is yesterday when the clocks change too", () => {
  assert.equal(formatWhen(new Date(2026, 2, 29, 0, 10), new Date(2026, 2, 30, 23, 50)), "Yesterday 00:10");
  assert.equal(formatWhen(new Date(2026, 9, 25, 0, 10), new Date(2026, 9, 26, 23, 50)), "Yesterday 00:10");
});

test("the full form of a moment has its seconds and timezone", () => {
  assert.equal(formatFull(new Date(2026, 11, 15, 12, 58, 4)), "Tue 15 Dec 2026, 12:58:04 CET");
});

test("a duration has no zero units", () => {
  const day = 86_400;
  const cases: [number, string][] = [
    [-3, "0s"],
    [0, "0s"],
    [45, "45s"],
    [59.6, "1m"],
    [102, "1m 42s"],
    [120, "2m"],
    [3600, "1h"],
    [13_610, "3h 46m"],
    [day, "1 day"],
    [41.9 * day, "41 days"],
  ];
  for (const [seconds, want] of cases) assert.equal(formatDuration(seconds), want);
});
