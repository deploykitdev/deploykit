import { apps, plausible, servers, templates, type Role, type Server, type Template, type TemplateService } from "../data";

// Volumes, ports and dependencies come from the running Plausible, so an
// install and a running app describe the same thing.

export const people = { marta: { name: "Marta Reis", email: "marta@northwind.dev" } };

/** Binary, like the servers' sizes. */
export function formatMemory(mb: number) {
  if (mb < 1024) return `${mb} MB`;
  return `${Number((mb / 1024).toFixed(1))} GB`;
}

/** formatGB keeps GB below 1, so a column of what is left compares: 7.3 GB, 0.9 GB. */
export const formatGB = (mb: number) => `${Number((mb / 1024).toFixed(1))} GB`;

/** A service's standing in its app: has a domain, only inside the app, or a database. */
export type Standing = "public" | "internal" | "database";

const standings: Record<Role, Standing> = { web: "public", storage: "public", worker: "internal", internal: "internal", cache: "internal", database: "database" };

export const standing = (s: { role: Role }) => standings[s.role];

const order: Standing[] = ["public", "internal", "database"];

export function byStanding(services: TemplateService[]) {
  return [...services].sort((a, b) => order.indexOf(standing(a)) - order.indexOf(standing(b)));
}

export function installed(template: Template) {
  for (const app of apps) {
    if (app.source.kind === "catalog" && app.source.template === template.slug) return { domain: app.domain, version: app.source.version };
  }
}

/** Licenses that let you self-host but are not open source. */
const sourceAvailable = new Set(["Sustainable Use", "BSL-1.1"]);
export const isSourceAvailable = (t: Template) => sourceAvailable.has(t.license);

export const catalog = [...templates].sort((a, b) => a.name.localeCompare(b.name, "en", { sensitivity: "base" }));

/** Memory deploykit leaves free on every server, for the system and for peaks. */
export const reserveMB = 1024;

export function fitOn(server: Server, needsMB: number) {
  const leftMB = server.memoryMB - server.memoryUsedMB - needsMB;
  const diskUsed = server.diskUsedGB / server.diskGB;
  return { leftMB, diskUsed, diskFreeGB: server.diskGB - server.diskUsedGB, fits: leftMB >= reserveMB };
}

export const byRoom = [...servers].sort((a, b) => b.memoryMB - b.memoryUsedMB - (a.memoryMB - a.memoryUsedMB));

export const maxMemoryMB = Math.max(...servers.map((s) => s.memoryMB));

export const template = templates.find((t) => t.slug === "plausible")!;

export const install = { name: "Stats", domain: "stats.northwind.dev", server: "fra-tools-1" };

const details: Record<string, { does: string; downloadMB: number }> = {
  plausible: { does: "The dashboard, and the script your sites load", downloadMB: 142 },
  plausible_db: { does: "Accounts, sites and goals", downloadMB: 104 },
  plausible_events_db: { does: "Every page view and event", downloadMB: 268 },
};

export const parts = template.services.map((s) => {
  const running = plausible.services.find((r) => r.name === s.name)!;
  return { ...s, ...details[s.name], volumes: running.volumes ?? [], dependsOn: running.dependsOn ?? [] };
});

export const downloadMB = parts.reduce((sum, p) => sum + p.downloadMB, 0);

/** Made for this install; made-up values, for the screen only. */
export const secrets = [
  { name: "SECRET_KEY_BASE", value: "example-secret-key-base" },
  { name: "TOTP_VAULT_KEY", value: "example-vault-key" },
  { name: "POSTGRES_PASSWORD", value: "example-password" },
];
