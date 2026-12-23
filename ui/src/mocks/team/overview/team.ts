import { dayKey, type CalendarDay } from "../../../components/CalendarHeatmap";
import { apps, at, daysAgo, servers as sharedServers, type Server, type Source } from "../../data";
import { listedApps, type ListedApp, type ListedService } from "../../manage/fixtures";
import { realtimeProblem } from "../../manage/shell";
import { appHealth, deploysByDay, diskForecast, events, inProgress, serverStatus, updates, uptime30d, type Health, type TeamEvent } from "../fixtures";

// The overview reads one Team, so the same page can be drawn for the team the
// other mocks share and for a large one, to see how it scales.

export type Install = typeof inProgress;
export type Forecast = typeof diskForecast;
export type AppProblem = { service: string; since: Date };

export type Team = {
  /** Problems first, then the newest deployment. */
  apps: ListedApp[];
  problems: Record<string, AppProblem>;
  health: Record<string, Health[]>;
  uptime: Record<string, number>;
  /** Problems first, then by name. */
  servers: Server[];
  /** Newest first. */
  events: TeamEvent[];
  installs: Install[];
  update?: (typeof updates)[number];
  /** The disk that fills first. */
  forecast: Forecast;
  backup: { at: Date; done: number; total: number; sizeGB: number; failed: { volume: string; app: string }[] };
  /** Deployments a day for the last year. */
  deploys: CalendarDay[];
  /** The app pages that are drawn, so only those link. */
  drawn: Set<string>;
};

const sortServers = (list: Server[]) =>
  [...list].sort((a, b) => Number(serverStatus(a).kind === "healthy") - Number(serverStatus(b).kind === "healthy") || a.name.localeCompare(b.name));

const backupRun = events.find((e) => e.kind === "backup")!;
const backedUp = apps.flatMap((a) => a.services.flatMap((s) => s.volumes ?? [])).filter((v) => v.backup);
const backedUpLastNight = backedUp.filter((v) => v.backup!.getTime() >= backupRun.at.getTime());

export const sharedTeam: Team = {
  apps: listedApps,
  problems: { backend: { service: "realtime", since: realtimeProblem.since } },
  health: appHealth,
  uptime: uptime30d,
  servers: sortServers(sharedServers),
  events,
  installs: [inProgress],
  update: updates[0],
  forecast: diskForecast,
  backup: { at: backupRun.at, done: backedUpLastNight.length, total: backedUp.length, sizeGB: backedUpLastNight.reduce((sum, v) => sum + v.sizeGB, 0), failed: [] },
  deploys: deploysByDay.map((d) => ({ date: dayKey(d.date), value: d.value })),
  drawn: new Set(["status", "analytics", "backend"]),
};


let seed = 42;
function random() {
  seed = (seed + 0x6d2b79f5) | 0;
  let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
  t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
  return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
}
const pick = <T>(list: T[]) => list[Math.floor(random() * list.length)];

const server = (name: string, gb: number, usedGB: number, mem: number, usedMem: number, cpu: number, i: number): Server => ({
  name,
  region: name.startsWith("hel") ? "Helsinki, Hetzner" : name.startsWith("ash") ? "Ashburn, Hetzner" : name.startsWith("nbg") ? "Nuremberg, Hetzner" : "Falkenstein, Hetzner",
  size: `${mem / 2048} vCPU, ${mem / 1024} GB`,
  memoryMB: mem,
  memoryUsedMB: usedMem,
  diskGB: gb,
  diskUsedGB: usedGB,
  cpu,
  address: `203.0.113.${60 + i}`,
});

const largeServers = sortServers([
  server("fra-web-1", 160, 131, 8192, 5243, 23, 0),
  server("fra-web-2", 160, 74, 8192, 4710, 12, 1),
  server("fra-web-3", 160, 141, 8192, 6020, 31, 2),
  server("fra-web-4", 160, 66, 8192, 3900, 17, 3),
  server("fra-tools-1", 320, 96, 16384, 6820, 18, 4),
  server("fra-tools-2", 320, 120, 16384, 9100, 22, 5),
  server("nbg-db-1", 640, 410, 32768, 21000, 34, 6),
  server("nbg-db-2", 640, 300, 32768, 18800, 29, 7),
  server("hel-web-1", 160, 58, 8192, 3500, 9, 8),
  server("hel-web-2", 160, 61, 8192, 4100, 14, 9),
  server("hel-worker-1", 320, 140, 16384, 8800, 41, 10),
  server("ash-web-1", 160, 49, 8192, 3300, 11, 11),
]);

const git = (repo: string): Source => ({ kind: "git", repo: `northwind/${repo}`, branch: "main", commit: "4f2a91c" });
const catalog = (template: string): Source => ({ kind: "catalog", template, version: "1.0.0" });

const largeList: [string, string, Source, string, ListedService["role"][]][] = [
  ["storefront", "storefront", git("storefront"), "fra-web-1", ["web", "worker"]],
  ["api", "api", git("api"), "fra-web-2", ["web", "worker", "database"]],
  ["checkout", "checkout", git("checkout"), "fra-web-3", ["web", "worker"]],
  ["admin", "admin", git("admin"), "fra-web-4", ["web"]],
  ["billing", "billing", git("billing"), "fra-web-2", ["web", "worker"]],
  ["search", "search", git("search"), "nbg-db-2", ["web", "internal"]],
  ["docs", "docs", git("docs"), "hel-web-1", ["web"]],
  ["mobile-api", "mobile-api", git("mobile-api"), "fra-web-3", ["web", "worker"]],
  ["webhooks", "webhooks", git("webhooks"), "hel-worker-1", ["worker"]],
  ["notifications", "notifications", git("notifications"), "hel-worker-1", ["worker", "cache"]],
  ["images", "images", git("images"), "hel-web-2", ["web", "storage"]],
  ["auth", "auth", git("auth"), "fra-web-4", ["web", "database"]],
  ["reports", "reports", git("reports"), "hel-worker-1", ["worker"]],
  ["partner-api", "partner-api", git("partner-api"), "ash-web-1", ["web"]],
  ["inventory", "inventory", git("inventory"), "fra-web-1", ["web", "worker"]],
  ["shipping", "shipping", git("shipping"), "fra-web-3", ["web"]],
  ["marketing", "marketing", git("marketing"), "hel-web-1", ["web"]],
  ["landing", "landing", git("landing"), "ash-web-1", ["web"]],
  ["exports", "exports", git("exports"), "hel-worker-1", ["worker"]],
  ["feature-flags", "feature-flags", git("feature-flags"), "fra-web-2", ["web", "cache"]],
  ["pricing", "pricing", git("pricing"), "fra-web-4", ["web"]],
  ["status-api", "status-api", git("status-api"), "ash-web-1", ["web"]],
  ["ledger", "ledger", git("ledger"), "nbg-db-1", ["web", "database"]],
  ["sync", "sync", git("sync"), "hel-worker-1", ["worker"]],
  ["edge", "edge", git("edge"), "hel-web-2", ["web"]],
  ["Plausible", "analytics", catalog("plausible"), "fra-tools-1", ["web", "database", "database"]],
  ["Supabase", "backend", catalog("supabase"), "fra-tools-2", ["web", "database", "internal", "storage"]],
  ["Uptime Kuma", "status", catalog("uptime-kuma"), "fra-tools-1", ["web"]],
  ["n8n", "automations", catalog("n8n"), "fra-tools-1", ["web", "database"]],
  ["Metabase", "metabase", { kind: "image", image: "metabase/metabase:v0.55.4" }, "fra-tools-2", ["web"]],
  ["Ghost", "blog", catalog("ghost"), "hel-web-1", ["web", "database"]],
  ["Gitea", "git", catalog("gitea"), "fra-tools-2", ["web", "database"]],
  ["Grafana", "grafana", catalog("grafana"), "fra-tools-1", ["web"]],
  ["Immich", "photos", catalog("immich"), "nbg-db-2", ["web", "worker", "database"]],
  ["Listmonk", "newsletter", catalog("listmonk"), "hel-web-2", ["web", "database"]],
  ["MinIO", "storage", catalog("minio"), "nbg-db-1", ["storage"]],
  ["Outline", "wiki", catalog("outline"), "fra-tools-2", ["web", "database"]],
  ["Penpot", "design", catalog("penpot"), "fra-tools-2", ["web", "worker", "database"]],
  ["Umami", "web-analytics", catalog("umami"), "hel-web-1", ["web", "database"]],
  ["Vaultwarden", "vault", catalog("vaultwarden"), "fra-tools-1", ["web"]],
];

const largeProblems: Record<string, AppProblem> = {
  checkout: { service: "worker", since: at(12, 20) },
  backend: { service: "realtime", since: realtimeProblem.since },
  search: { service: "meilisearch", since: at(10, 5) },
};

const deploysToday: [string, number, number][] = [
  ["storefront", 14, 312],
  ["api", 9, 188],
  ["checkout", 6, 97],
  ["admin", 5, 143],
  ["billing", 4, 66],
  ["mobile-api", 3, 201],
  ["docs", 2, 74],
  ["auth", 2, 58],
  ["notifications", 2, 119],
  ["inventory", 1, 41],
  ["pricing", 1, 23],
  ["edge", 1, 35],
];
const todayTotal = deploysToday.reduce((sum, [, n]) => sum + n, 0);
const people = ["Marta Reis", "Inês Duarte", "Tomás Vale", "Rui Costa", "Ana Lopes"];

// The latest build is the latest deployment, so build numbers count down with the time.
const deployEvents: TeamEvent[] = deploysToday.flatMap(([app, n, last]) =>
  Array.from({ length: n }, () => 8 * 60 + Math.floor(random() * (4 * 60 + 55)))
    .sort((a, b) => b - a)
    .map((minutes, i) => {
      const entry = largeList.find((a) => a[0] === app)!;
      return {
        kind: "deploy" as const,
        title: `${app} #${last - i} deployed`,
        app,
        server: entry[3],
        by: pick(people),
        at: at(Math.floor(minutes / 60), minutes % 60, Math.floor(random() * 60)),
        state: { kind: "healthy" as const, label: "Live" },
      };
    }),
);

const largeEvents: TeamEvent[] = ([
  ...deployEvents,
  { kind: "install", title: "Installing Plausible as Stats", app: "Stats", server: "fra-tools-1", by: "Marta Reis", at: at(13, 2), state: { kind: "running", label: "Installing" } },
  { kind: "install", title: "Installing Umami as Site stats", app: "Site stats", server: "hel-web-2", by: "Rui Costa", at: at(12, 59), state: { kind: "running", label: "Installing" } },
  // A redeploy that tried to fix checkout and failed its health check.
  { kind: "deploy", title: "checkout #98 failed", app: "checkout", server: "fra-web-3", by: "Tomás Vale", at: at(12, 41, 12), state: { kind: "error", label: "Failed" } },
  { kind: "unhealthy", title: "worker in checkout is unhealthy", app: "checkout", server: "fra-web-3", at: at(12, 20), state: { kind: "error", label: "Unhealthy" } },
  { kind: "unhealthy", title: "realtime in Supabase is unhealthy", app: "Supabase", server: "fra-tools-2", at: realtimeProblem.since, state: { kind: "error", label: "Unhealthy" } },
  { kind: "unhealthy", title: "meilisearch in search is unhealthy", app: "search", server: "nbg-db-2", at: at(10, 5), state: { kind: "error", label: "Unhealthy" } },
  { kind: "warning", title: "fra-web-1 disk passed 80%", server: "fra-web-1", at: at(9, 40), state: { kind: "warning", label: "Disk almost full" } },
  { kind: "warning", title: "fra-web-3 disk passed 80%", server: "fra-web-3", at: at(7, 15), state: { kind: "warning", label: "Disk almost full" } },
  { kind: "backup", title: "Backup of n8n_data failed", app: "n8n", at: at(3, 4), state: { kind: "error", label: "Failed" } },
  { kind: "backup", title: "Backed up 37 of 38 volumes, 412 GB, in 21m 40s", at: at(3, 0), state: { kind: "warning", label: "1 failed" } },
] satisfies TeamEvent[]).sort((a, b) => b.at.getTime() - a.at.getTime());

function partName(slug: string, roles: ListedService["role"][], i: number) {
  const role = roles[i];
  if (role === "web") return slug;
  const same = roles.filter((r) => r === role).length;
  const nth = roles.slice(0, i).filter((r) => r === role).length + 1;
  return `${slug}-${role}${same > 1 ? `-${nth}` : ""}`;
}

const largeApps: ListedApp[] = largeList
  .map(([name, slug, source, srv, roles]) => {
    const problem = largeProblems[slug];
    const today = deployEvents.filter((e) => e.app === name);
    const deployed = today.length ? new Date(Math.max(...today.map((e) => e.at.getTime()))) : daysAgo(1 + Math.floor(random() * 40), 8 + Math.floor(random() * 10), Math.floor(random() * 60));
    const parts: ListedService[] = roles.map((role, i) => ({ name: partName(slug, roles, i), role, state: problem && i === roles.length - 1 ? "unhealthy" : "running" }));
    return { slug, name, source, server: srv, services: [], created: daysAgo(60 + Math.floor(random() * 300)), parts, memoryMB: 60 + Math.floor(random() * 2200), deployed };
  })
  .sort((a, b) => Number(!largeProblems[a.slug]) - Number(!largeProblems[b.slug]) || b.deployed.getTime() - a.deployed.getTime());

const hourOf = (d: Date) => (d.getHours() - 14 + 24) % 24;

export const largeTeam: Team = {
  apps: largeApps,
  problems: largeProblems,
  health: Object.fromEntries(
    largeApps.map((a) => {
      const p = largeProblems[a.slug];
      return [a.slug, Array.from({ length: 24 }, (_, i): Health => (p && i >= hourOf(p.since) ? "degraded" : "up"))];
    }),
  ),
  uptime: Object.fromEntries(largeApps.map((a) => [a.slug, largeProblems[a.slug] ? 99.4 + random() * 0.4 : 99.9 + random() * 0.1])),
  servers: largeServers,
  events: largeEvents,
  installs: [
    inProgress,
    { ...inProgress, app: "Site stats", template: "umami", slug: "site-stats", server: "hel-web-2", by: "Rui Costa", started: at(12, 59), step: "Images", steps: ["Images", "Volumes", "Umami", "Domain"], done: 0, soFar: "4m 12s", left: "about 2 min" },
  ],
  update: updates[0],
  forecast: { server: "fra-web-3", gbPerDay: 2.4, leftGB: 19, days: 8 },
  backup: { at: at(3, 0), done: 37, total: 38, sizeGB: 412, failed: [{ volume: "n8n_data", app: "n8n" }] },
  deploys: deploysByDay.map((d, i, all) => ({
    date: dayKey(d.date),
    value: i === all.length - 1 ? todayTotal : d.value * 5 + Math.floor(random() * 6) * (d.value > 0 ? 1 : 0),
  })),
  drawn: new Set(["status", "analytics", "backend"]),
};
