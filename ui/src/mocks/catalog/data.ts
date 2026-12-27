import type { Standing } from "../../components/ServiceMark";
import { apps, servers, templates, type Role, type Template } from "../data";

export const people = { marta: { name: "Marta Reis", email: "marta@northwind.dev" } };

/** Binary, like the servers' sizes. */
export function formatMemory(mb: number) {
  if (mb < 1024) return `${mb} MB`;
  return `${Number((mb / 1024).toFixed(1))} GB`;
}

const standings: Record<Role, Standing> = { web: "public", storage: "public", worker: "internal", internal: "internal", cache: "internal", database: "database" };

export const standing = (s: { role: Role }) => standings[s.role];

export function installed(template: Template) {
  return apps.some((app) => app.source.kind === "catalog" && app.source.template === template.slug);
}

export const catalog = [...templates].sort((a, b) => a.name.localeCompare(b.name, "en", { sensitivity: "base" }));

export const byRoom = [...servers].sort((a, b) => b.memoryMB - b.memoryUsedMB - (a.memoryMB - a.memoryUsedMB));

export const maxMemoryMB = Math.max(...servers.map((s) => s.memoryMB));
