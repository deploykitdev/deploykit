import type { ServerMetrics } from "../../api.ts";
import { formatClock, formatSpan } from "../../format.ts";
import { locale, t } from "../../lang/index.ts";

export const DAY_MS = 86_400_000;
export const WEEK_MS = 7 * DAY_MS;

const clockOffAfterSeconds = 60;
const furthestFullInDays = 365;

const KIB = 1024;
const KB = 1000;

export type Amount = { value: string; unit: string };

function number(n: number, decimals: number) {
  return new Intl.NumberFormat(locale(), { maximumFractionDigits: decimals }).format(n);
}

function scaled(n: number, base: number, units: string[]): Amount {
  let step = 0;
  while (step < units.length - 1 && Math.round(n) >= 1000) {
    n /= base;
    step++;
  }
  return { value: number(n, step > 0 && n < 100 ? 1 : 0), unit: units[step] };
}

export function size(bytes: number): Amount {
  return scaled(bytes / KIB ** 2, KIB, [t("MB"), t("GB"), t("TB")]);
}

export function rate(bytesPerSecond: number): Amount {
  return scaled(bytesPerSecond / KB, KB, [t("KB/s"), t("MB/s"), t("GB/s")]);
}

export function written({ value, unit }: Amount) {
  return `${value} ${unit}`;
}

export function percent(part: number, whole: number) {
  return whole > 0 ? (part / whole) * 100 : 0;
}

export type UsagePeriod = "live" | "day" | "week";

const readingMs = { day: 60_000, week: 3_600_000 };

export function readingsTime(first: ServerMetrics, last: ServerMetrics, period: UsagePeriod, now?: Date) {
  const from = new Date(first.time);
  if (period === "live") return formatClock(from, { seconds: true });
  return formatSpan(from, new Date(Date.parse(last.time) + readingMs[period]), now);
}

const liveReadings = 60;

export function withNewer(readings: ServerMetrics[], newer: ServerMetrics[]) {
  if (newer.length === 0) return readings;
  const from = Date.parse(newer[0].time);
  return [...readings.filter((r) => Date.parse(r.time) < from), ...newer].slice(-liveReadings);
}

export type DiskGrowth = { daysLeft: number; bytesPerDay: number };

export function diskGrowth(hours: ServerMetrics[]): DiskGrowth | undefined {
  const first = hours[0];
  const last = hours.at(-1);
  if (!first || !last) return undefined;
  const days = (Date.parse(last.time) - Date.parse(first.time)) / DAY_MS;
  const grown = last.diskUsed - first.diskUsed;
  if (days < 1 || grown <= 0) return undefined;
  const bytesPerDay = grown / days;
  const daysLeft = Math.max(0, Math.floor((last.diskTotal - last.diskUsed) / bytesPerDay));
  return daysLeft <= furthestFullInDays ? { daysLeft, bytesPerDay } : undefined;
}

export function clockIsOff(offsetSeconds: number | undefined): offsetSeconds is number {
  return offsetSeconds !== undefined && Math.abs(offsetSeconds) >= clockOffAfterSeconds;
}
