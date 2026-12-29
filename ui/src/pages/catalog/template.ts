import type { ServiceKind, Template, TemplateNeed, TemplateQuestion, TemplateSummary } from "../../api.ts";
import type { NamedService } from "../../components/NamedServiceMarks.tsx";
import type { Standing } from "../../components/ServiceMark.tsx";
import { t } from "../../lang/index.ts";

const kindTitles: Record<ServiceKind, string> = {
  postgres: "PostgreSQL",
  mysql: "MySQL",
  mariadb: "MariaDB",
  mongodb: "MongoDB",
  clickhouse: "ClickHouse",
  redis: "Redis",
};

export const kindTitle = (kind: ServiceKind) => kindTitles[kind];

export const needTitle = (need: TemplateNeed) => `${kindTitles[need.engine]} ${need.version}`;

export function serviceStanding(template: Pick<TemplateSummary, "domains">, service: { name: string; kind?: ServiceKind }): Standing {
  if (service.kind && service.kind !== "redis") return "database";
  return template.domains?.some((d) => d.service === service.name) ? "public" : "internal";
}

const standingRoles = {
  public: () => t("Opens in the browser"),
  internal: () => t("Internal"),
  database: () => t("Database"),
};

const withoutRegistryAndOwner = (image: string) => image.slice(image.lastIndexOf("/") + 1);

export function lastingServices(template: TemplateSummary): NamedService[] {
  const lasting = template.services
    .filter((s) => !s.runOnce)
    .map((s): NamedService => {
      const standing = serviceStanding(template, s);
      return { name: s.name, machineNamed: true, standing, role: s.kind ? kindTitle(s.kind) : standingRoles[standing](), about: s.about, image: withoutRegistryAndOwner(s.image) };
    });
  const needed = (template.needs ?? []).map((n): NamedService => ({ name: needTitle(n), machineNamed: false, standing: "database", role: t("Set up by deploykit"), about: n.about }));
  return [...lasting, ...needed];
}

export function databaseTitles(template: TemplateSummary): string[] {
  const kinds = [...(template.needs ?? []).map((n) => n.engine), ...template.services.flatMap((s) => (s.kind && !s.runOnce ? [s.kind] : []))];
  return [...new Set(kinds)].map(kindTitle);
}

export function servicesText(n: number) {
  return t("{n, plural, one {# service} other {# services}}", { n });
}

export function licenseName(license: string) {
  return license.startsWith("LicenseRef-") ? t("{name} License", { name: license.slice("LicenseRef-".length).replaceAll("-", " ") }) : license;
}

export function catalogSearch(category: string, query: string) {
  const params = new URLSearchParams();
  if (category) params.set("category", category);
  if (query) params.set("q", query);
  return params.size > 0 ? `?${params}` : "";
}

export function matchesSearch(template: TemplateSummary, categoryTitle: string, query: string) {
  const text = `${template.name} ${template.tagline} ${categoryTitle}`.toLowerCase();
  return query
    .toLowerCase()
    .split(/\s+/)
    .every((word) => text.includes(word));
}

type Asked = { questions: TemplateQuestion[]; groups: { title: string; count: number; optional: boolean }[]; secrets: number };

export function asked(template: Pick<Template, "variables">): Asked {
  const result: Asked = { questions: [], groups: [], secrets: 0 };
  for (const { ask, generate } of template.variables ?? []) {
    if (generate) result.secrets++;
    if (!ask) continue;
    if (!ask.group) {
      result.questions.push(ask);
      continue;
    }
    let group = result.groups.find((g) => g.title === ask.group);
    if (!group) result.groups.push((group = { title: ask.group, count: 0, optional: true }));
    group.count++;
    group.optional &&= !!ask.optional;
  }
  return result;
}
