import type { LogLine } from "../../components/LogLines";
import { apps, at, daysAgo, plausible, templates, type App, type Role, type Service, type ServiceState } from "../data";

export const released = daysAgo(2, 15, 20);

export const backups = { every: "Every night at 03:00", kept: "14 days", place: "northwind-backups" };

export type ListedService = Pick<Service, "name" | "role" | "state"> &
  Partial<Pick<Service, "image" | "tag" | "cpu" | "memoryMB" | "memoryLimitMB" | "port" | "domain" | "volumes" | "dependsOn" | "restarts" | "started">>;

export type ListedApp = App & { parts: ListedService[]; memoryMB: number; deployed: Date };

const up = (...parts: [string, Role][]): ListedService[] => parts.map(([name, role]) => ({ name, role, state: "running" }));

// The four apps without services in data.ts. n8n and Metabase fit in what the
// other apps leave of fra-tools-1's used memory.
const listed: Record<string, Pick<ListedApp, "parts" | "memoryMB" | "deployed">> = {
  api: { parts: up(["api", "web"], ["queue", "worker"], ["postgres", "database"]), memoryMB: 742, deployed: at(11, 42) },
  docs: { parts: up(["docs", "web"]), memoryMB: 58, deployed: at(9, 12) },
  automations: { parts: up(["n8n", "web"], ["postgres", "database"]), memoryMB: 392, deployed: daysAgo(14, 16, 8) },
  metabase: { parts: up(["metabase", "web"]), memoryMB: 986, deployed: daysAgo(23, 11, 30) },
};

export const total = (app: App, of: (s: Service) => number) => app.services.reduce((sum, s) => sum + of(s), 0);
export const diskGB = (s: Service) => (s.volumes ?? []).reduce((sum, v) => sum + v.sizeGB, 0);
export const isHealthy = (services: { state: ServiceState }[]) => services.every((s) => s.state === "running");
export const usedBy = (app: App, name: string) => app.services.filter((s) => s.dependsOn?.includes(name)).map((s) => s.name);

// A restart after a failed check is not a deployment.
function latestStart(app: App) {
  return new Date(Math.max(...app.services.filter((s) => !s.restarts).map((s) => s.started.getTime())));
}

export const updatePlan = plausible.services.map((s) => ({
  service: s,
  next: templates.find((t) => t.slug === "plausible")!.services.find((t) => t.name === s.name)!.tag,
}));

const one = (v: number) => String(Number(v.toFixed(1)));
export const memory = (mb: number) => (mb < 1000 ? `${Math.round(mb)} MB` : `${one(mb / 1024)} GB`);
export const split = (text: string) => text.split(" ") as [string, string];
export const disk = (gb: number) => `${one(gb)} GB`;

export const listedApps: ListedApp[] = apps
  .map((app) =>
    app.services.length
      ? {
          ...app,
          parts: app.services,
          memoryMB: total(app, (s) => s.memoryMB),
          deployed: latestStart(app),
        }
      : { ...app, ...listed[app.slug] },
  )
  .sort((a, b) => Number(isHealthy(a.parts)) - Number(isHealthy(b.parts)) || b.deployed.getTime() - a.deployed.getTime());

/** plausible_events_db's memory in GB, hourly up to 13:00. */
export const eventsMemory = [1.42, 1.44, 1.47, 1.46, 1.49, 1.51, 1.5, 1.52, 1.53, 1.52, 1.54, 1.55, 1.55, 1.71, 1.66, 1.63, 1.64, 1.66, 1.7, 1.73, 1.75, 1.77, 1.79, 1.8];
export const hours = eventsMemory.map((_, i) => `${String((i + 14) % 24).padStart(2, "0")}:00`);

export const kumaLog: LogLine[] = [
  { time: at(13, 1, 31), text: "[MONITOR] INFO: Monitor #2 'api': Successful Response: 43 ms | Interval: 60 seconds | Type: http" },
  { time: at(13, 1, 44), text: "[MONITOR] INFO: Monitor #3 'docs': Successful Response: 31 ms | Interval: 60 seconds | Type: http" },
  { time: at(13, 2, 2), text: "[MONITOR] INFO: Monitor #4 'flows': Successful Response: 97 ms | Interval: 60 seconds | Type: http" },
  { time: at(13, 2, 18), text: "[MONITOR] INFO: Monitor #1 'shop': Successful Response: 84 ms | Interval: 60 seconds | Type: http" },
  { time: at(13, 2, 31), text: "[MONITOR] INFO: Monitor #2 'api': Successful Response: 41 ms | Interval: 60 seconds | Type: http" },
  { time: at(13, 2, 44), text: "[MONITOR] INFO: Monitor #3 'docs': Successful Response: 29 ms | Interval: 60 seconds | Type: http" },
  { time: at(13, 3, 2), text: "[MONITOR] INFO: Monitor #4 'flows': Successful Response: 94 ms | Interval: 60 seconds | Type: http" },
  { time: at(13, 3, 18), text: "[MONITOR] INFO: Monitor #1 'shop': Successful Response: 81 ms | Interval: 60 seconds | Type: http" },
  { time: at(13, 3, 31), text: "[MONITOR] INFO: Monitor #2 'api': Successful Response: 44 ms | Interval: 60 seconds | Type: http" },
  { time: at(13, 3, 44), text: "[MONITOR] INFO: Monitor #3 'docs': Successful Response: 27 ms | Interval: 60 seconds | Type: http" },
];

export const eventsLog: LogLine[] = [
  { time: at(13, 1, 9), text: "<Information> plausible_events_db.events_v2: Merged 5 parts into 202612_4796_4811_3, 2.18 MiB" },
  { time: at(13, 1, 40), text: "<Information> plausible_events_db.sessions_v2: Merged 4 parts into 202612_4802_4812_2, 1.06 MiB" },
  { time: at(13, 2, 12), text: "<Warning> MemoryTracker: Peak memory usage (total): 1.79 GiB, near the 1.80 GiB server limit", tone: "warning" },
  { time: at(13, 2, 12), text: "<Information> MergeTreeBackgroundExecutor: Postponed 1 merge until memory is free" },
  { time: at(13, 2, 51), text: "<Information> plausible_events_db.events_v2: Merged 3 parts into 202612_4812_4818_1, 0.74 MiB" },
  { time: at(13, 3, 20), text: "<Information> executeQuery: Read 18,204 rows, 1.31 MiB in 0.014 sec" },
  { time: at(13, 3, 48), text: "<Information> executeQuery: Read 2,911 rows, 214.00 KiB in 0.004 sec" },
];
