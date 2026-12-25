import assert from "node:assert/strict";
import { test } from "node:test";
import type { ServerMetrics } from "../../api.ts";
import { clockIsOff, diskGrowth, percent, rate, readingsTime, size, withNewer, written } from "./usage.ts";

const GB = 1024 ** 3;

const hour = (h: number, diskUsedGB: number, diskTotalGB = 100): ServerMetrics => ({
  time: new Date(Date.UTC(2026, 11, 1, h)).toISOString(),
  samples: 1800,
  cores: 2,
  cpu: 0.2,
  cpuPeak: 0.5,
  memoryUsed: GB,
  memoryPeak: GB,
  memoryTotal: 4 * GB,
  diskUsed: diskUsedGB * GB,
  diskTotal: diskTotalGB * GB,
  networkInPerSecond: 0,
  networkInPerSecondPeak: 0,
  networkOutPerSecond: 0,
  networkOutPerSecondPeak: 0,
});

test("sizes read as free -h and df -h show them", () => {
  assert.equal(written(size(637 * 1024 ** 2)), "637 MB");
  assert.equal(written(size(7.72 * GB)), "7.7 GB");
  assert.equal(written(size(160 * GB)), "160 GB");
  assert.equal(written(size(2 * 1024 * GB)), "2 TB");
  assert.equal(written(size(0)), "0 MB");
});

test("a size never shows a thousand of its unit", () => {
  assert.equal(written(size(999.6 * 1024 ** 2)), "1 GB");
});

test("network rates count in thousands", () => {
  assert.equal(written(rate(0)), "0 KB/s");
  assert.equal(written(rate(850_000)), "850 KB/s");
  assert.equal(written(rate(4_200_000)), "4.2 MB/s");
  assert.equal(written(rate(1_250_000_000)), "1.3 GB/s");
});

test("a share of nothing is nothing", () => {
  assert.equal(percent(1, 0), 0);
  assert.equal(percent(1, 4), 25);
});

test("disk growth says when the disk is full", () => {
  assert.deepEqual(diskGrowth([hour(0, 40), hour(24, 44), hour(48, 50)]), { daysLeft: 10, bytesPerDay: 5 * GB });
});

test("a disk past its last day of room is full in 0 days", () => {
  assert.equal(diskGrowth([hour(0, 80), hour(24, 99)])?.daysLeft, 0);
});

test("disk growth needs a day of history", () => {
  assert.equal(diskGrowth([]), undefined);
  assert.equal(diskGrowth([hour(0, 40)]), undefined);
  assert.equal(diskGrowth([hour(0, 40), hour(23, 60)]), undefined);
});

test("a disk that shrinks, holds or has over a year of room makes no forecast", () => {
  assert.equal(diskGrowth([hour(0, 40), hour(48, 30)]), undefined);
  assert.equal(diskGrowth([hour(0, 40), hour(48, 40)]), undefined);
  assert.equal(diskGrowth([hour(0, 40), hour(48, 40.1)]), undefined);
});

test("a clock is off from a minute either way", () => {
  assert.equal(clockIsOff(undefined), false);
  assert.equal(clockIsOff(59), false);
  assert.equal(clockIsOff(60), true);
  assert.equal(clockIsOff(-3600), true);
});

test("newer readings push out the oldest and replace any they repeat", () => {
  const all = Array.from({ length: 60 }, (_, h) => hour(h, 40));
  assert.deepEqual(withNewer(all, []), all);
  assert.deepEqual(withNewer([], all), all);
  assert.deepEqual(withNewer(all, [hour(60, 41)]), [...all.slice(1), hour(60, 41)]);
  assert.deepEqual(withNewer(all, [hour(58, 41), hour(59, 41)]), [...all.slice(0, 58), hour(58, 41), hour(59, 41)]);
});

test("readings from a clock set back take over from those after it", () => {
  assert.deepEqual(withNewer([hour(10, 40), hour(11, 40)], [hour(5, 41)]), [hour(5, 41)]);
});

test("a point on a graph says when its readings are from", () => {
  const at = (day: number, h: number, m = 0, s = 0) => ({ ...hour(0, 40), time: new Date(2026, 11, day, h, m, s).toISOString() });
  const now = new Date(2026, 11, 16, 13, 4);
  assert.equal(readingsTime(at(16, 13, 3, 58), at(16, 13, 3, 58), "live", now), "13:03:58");
  assert.equal(readingsTime(at(16, 9, 0), at(16, 9, 11), "day", now), "09:00–09:12");
  assert.equal(readingsTime(at(15, 23, 54), at(16, 0, 5), "day", now), "Yesterday 23:54–00:06");
  assert.equal(readingsTime(at(9, 14), at(9, 15), "week", now), "Wed 9 Dec, 14:00–16:00");
});
