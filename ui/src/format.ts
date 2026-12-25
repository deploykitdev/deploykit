const clock = new Intl.DateTimeFormat("en-GB", { hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
const clockSeconds = new Intl.DateTimeFormat("en-GB", { hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23" });
const weekday = new Intl.DateTimeFormat("en-GB", { weekday: "short" });
const dayMonth = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short" });
const dayMonthYear = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", year: "numeric" });
const zone = new Intl.DateTimeFormat("en-GB", { timeZoneName: "short" });
const relative = new Intl.RelativeTimeFormat("en", { numeric: "always" });

function startOfDay(d: Date) {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate());
}

/**
 * formatClock: 12:58, or 12:56:49 with seconds (log lines, a Details
 * "Started", an "as of" stamp), or 12:56:49.204 with milliseconds, which
 * only the log table shows.
 */
export function formatClock(d: Date, { seconds = false, milliseconds = false } = {}) {
  if (milliseconds) return `${clockSeconds.format(d)}.${String(d.getMilliseconds()).padStart(3, "0")}`;
  return (seconds ? clockSeconds : clock).format(d);
}

/**
 * formatWhen: the short form of a moment. 12:58 today, Yesterday 17:20,
 * Mon 17:20 for 2 to 6 days back, then 2 Dec, with the year only outside
 * this year: 2 Mar 2027.
 */
export function formatWhen(d: Date, now = new Date()) {
  const days = Math.round((startOfDay(now).getTime() - startOfDay(d).getTime()) / 86_400_000);
  if (days === 0) return formatClock(d);
  if (days === 1) return `Yesterday ${formatClock(d)}`;
  if (days > 1 && days < 7) return `${weekday.format(d)} ${formatClock(d)}`;
  return formatDate(d, now);
}

/** formatDate: 2 Dec, or 2 Mar 2027 outside this year. */
export function formatDate(d: Date, now = new Date()) {
  return (d.getFullYear() === now.getFullYear() ? dayMonth : dayMonthYear).format(d);
}

/** formatDay: a day with its weekday, for calendars: Mon 9 Nov, or Mon 9 Nov 2025 outside this year. */
export function formatDay(d: Date, now = new Date()) {
  return `${weekday.format(d)} ${formatDate(d, now)}`;
}

export function formatSpan(from: Date, to: Date, now = new Date()) {
  const days = Math.round((startOfDay(now).getTime() - startOfDay(from).getTime()) / 86_400_000);
  const span = `${formatClock(from)}–${formatClock(to)}`;
  if (days === 0) return span;
  return days === 1 ? `Yesterday ${span}` : `${formatDay(from, now)}, ${span}`;
}

/** formatFull: the tooltip behind every short time: Tue 15 Dec 2026, 12:58:04 CET. */
export function formatFull(d: Date) {
  const tz = zone.formatToParts(d).find((p) => p.type === "timeZoneName")?.value ?? "";
  return `${weekday.format(d)} ${dayMonthYear.format(d)}, ${clockSeconds.format(d)} ${tz}`.trim();
}

/**
 * formatDuration: 45s, 2m 4s, 3h 46m, 41 days. No zero units, no padded
 * seconds. A running one is written with "so far" by the caller.
 */
export function formatDuration(seconds: number) {
  const s = Math.max(0, Math.round(seconds));
  if (s < 60) return `${s}s`;
  if (s < 3600) {
    const m = Math.floor(s / 60);
    const rest = s % 60;
    return rest ? `${m}m ${rest}s` : `${m}m`;
  }
  if (s < 86_400) {
    const h = Math.floor(s / 3600);
    const m = Math.floor((s % 3600) / 60);
    return m ? `${h}h ${m}m` : `${h}h`;
  }
  const days = Math.floor(s / 86_400);
  return days === 1 ? "1 day" : `${days} days`;
}

/** formatAgo: only for how fresh a push or a check is: 20 seconds ago, 3 hours ago. */
export function formatAgo(d: Date, now = new Date()) {
  const s = Math.round((now.getTime() - d.getTime()) / 1000);
  if (s < 60) return relative.format(-s, "second");
  if (s < 3600) return relative.format(-Math.floor(s / 60), "minute");
  if (s < 86_400) return relative.format(-Math.floor(s / 3600), "hour");
  return relative.format(-Math.floor(s / 86_400), "day");
}
