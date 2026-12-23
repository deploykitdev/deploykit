import type { StatusKind } from "../../components/StatusLabel";
import { at, daysAgo, type Server } from "../data";

export const percent = (used: number, of: number) => Math.round((used / of) * 100);

/** The meters a server shows, in percent used. */
export const metrics = (s: Server) => ({ cpu: s.cpu, memory: percent(s.memoryUsedMB, s.memoryMB), disk: percent(s.diskUsedGB, s.diskGB) });

/** A server's state in words: past 80% the word says what it means. */
export function serverStatus(s: Server): { kind: StatusKind; label: string } {
  const m = metrics(s);
  if (m.disk >= 80) return { kind: "warning", label: "Disk almost full" };
  if (m.memory >= 80) return { kind: "warning", label: "Memory almost full" };
  return { kind: "healthy", label: "Healthy" };
}

// Hourly buckets from 14:00 yesterday to the 13:00 bucket today, the same
// hours as `hours` in manage/fixtures. Every series ends on the figures the
// other pages already show.

export type Health = "up" | "degraded" | "down";

const day = (fill: Health, from?: number, as?: Health): Health[] => Array.from({ length: 24 }, (_, i) => (from !== undefined && i >= from ? as! : fill));

/** Each app's health per hour. realtime has failed its checks since 11:38, the 11:00 bucket. */
export const appHealth: Record<string, Health[]> = {
  storefront: day("up"),
  api: day("up"),
  docs: day("up"),
  analytics: day("up"),
  backend: day("up", 21, "degraded"),
  status: day("up"),
  automations: day("up"),
  metabase: day("up"),
};

/** Each app's uptime over 30 days, from deploykit's checks on its domain, in percent. */
export const uptime30d: Record<string, number> = {
  storefront: 99.99, api: 99.97, docs: 100, analytics: 99.95, backend: 99.62, status: 100, automations: 99.99, metabase: 99.9,
};

/** When fra-web-1's disk fills at the rate of the last 14 days. */
export const diskForecast = { server: "fra-web-1", gbPerDay: 1.1, leftGB: 29, days: 26 };

/** Apps the team is installing right now: the Stats install on the Installing page. */
export const inProgress = {
  app: "Stats",
  template: "plausible",
  slug: "stats",
  server: "fra-tools-1",
  by: "Marta Reis",
  started: at(13, 2),
  step: "Databases",
  steps: ["Images", "Volumes", "Databases", "Plausible", "Domain"],
  done: 2,
  soFar: "1m 14s",
  left: "about 37s",
};

export const updates = [{ app: "Plausible", slug: "analytics", template: "plausible", from: "2.1.4", to: "2.2.0", released: daysAgo(2, 15, 20) }];

export type TeamEvent = {
  kind: "install" | "deploy" | "restart" | "unhealthy" | "warning" | "backup" | "release";
  title: string;
  app?: string;
  server?: string;
  by?: string;
  /** When it happened; for a deployment, when it went live, as the apps table's Deployed shows. */
  at: Date;
  state: { kind: StatusKind; label: string };
};

/** Everything that happened across the team since yesterday, newest first. */
export const events: TeamEvent[] = [
  { kind: "install", title: "Installing Plausible as Stats", app: "Stats", server: "fra-tools-1", by: "Marta Reis", at: at(13, 2), state: { kind: "running", label: "Installing" } },
  { kind: "deploy", title: "storefront #218 deployed", app: "storefront", server: "fra-web-1", by: "Marta Reis", at: at(13, 0, 1), state: { kind: "healthy", label: "Live" } },
  { kind: "restart", title: "realtime restarted after 3 failed health checks", app: "Supabase", server: "fra-tools-1", by: "deploykit", at: at(12, 51), state: { kind: "error", label: "Still unhealthy" } },
  { kind: "deploy", title: "api #94 deployed", app: "api", server: "fra-web-2", by: "Tomás Vale", at: at(11, 42), state: { kind: "healthy", label: "Live" } },
  { kind: "unhealthy", title: "realtime in Supabase is unhealthy", app: "Supabase", server: "fra-tools-1", at: at(11, 38), state: { kind: "error", label: "Unhealthy" } },
  { kind: "deploy", title: "storefront #217 deployed", app: "storefront", server: "fra-web-1", by: "Inês Duarte", at: at(10, 32, 38), state: { kind: "finished", label: "Replaced" } },
  { kind: "warning", title: "fra-web-1 disk passed 80%", server: "fra-web-1", at: at(9, 40), state: { kind: "warning", label: "Disk almost full" } },
  { kind: "deploy", title: "docs #57 deployed", app: "docs", server: "fra-web-2", by: "Marta Reis", at: at(9, 12, 12), state: { kind: "healthy", label: "Live" } },
  { kind: "backup", title: "Backed up 5 volumes, 29.3 GB, in 4m 12s", at: at(3, 0), state: { kind: "healthy", label: "Done" } },
  { kind: "deploy", title: "storefront #216 deployed", app: "storefront", server: "fra-web-1", by: "Tomás Vale", at: daysAgo(1, 17, 20), state: { kind: "finished", label: "Replaced" } },
  { kind: "deploy", title: "api #93 deployed", app: "api", server: "fra-web-2", by: "Inês Duarte", at: daysAgo(1, 15, 6), state: { kind: "finished", label: "Replaced" } },
];

/** Deployments per day over the last 14 days, oldest first; the last is today. */
const deploysPerDay = [3, 5, 0, 0, 4, 6, 3, 5, 4, 1, 0, 2, 2, 4].map((value, i) => {
  const d = daysAgo(13 - i);
  return { label: d.toLocaleDateString("en-GB", { day: "numeric", month: "short" }), value };
});

/**
 * Deployments per day for the last year, oldest first, in whole weeks from
 * Monday 15 Dec 2025 to today. The team got busier through the year, slows
 * at weekends, went quiet over Christmas and two weeks in August, and the
 * last 14 days are deploysPerDay.
 */
export const deploysByDay: { date: Date; value: number }[] = (() => {
  let seed = 7;
  const random = () => {
    seed = (seed + 0x6d2b79f5) | 0;
    let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
  const poisson = (rate: number) => {
    const limit = Math.exp(-rate);
    let k = 0;
    for (let p = random(); p > limit; p *= random()) k++;
    return k;
  };
  const days = 52 * 7 + 3;
  return Array.from({ length: days }, (_, i) => {
    const date = daysAgo(days - 1 - i, 0, 0);
    const back = days - 1 - i;
    if (back < deploysPerDay.length) return { date, value: deploysPerDay[deploysPerDay.length - 1 - back].value };
    const weekend = date.getDay() === 0 || date.getDay() === 6;
    const month = date.getMonth();
    const holiday = (month === 11 && date.getDate() >= 22) || (month === 0 && date.getDate() <= 2) || (month === 7 && date.getDate() >= 3 && date.getDate() <= 16);
    const rate = holiday ? 0.1 : weekend ? 0.3 : 0.6 + (3.6 * i) / days + (month === 9 || month === 10 ? 1.2 : 0);
    return { date, value: poisson(rate) };
  });
})();
