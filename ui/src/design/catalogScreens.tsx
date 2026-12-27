import type { ReactNode } from "react";
import { ApiError, type App, type Catalog, type Server, type ServerMetrics, type Template, type User } from "../api";
import { screenOrganization } from "../mocks/data";
import { CatalogView } from "../pages/catalog/Catalog";
import { CatalogAppView } from "../pages/catalog/CatalogApp";
import { InstallView } from "../pages/catalog/Install";
import { ShellView } from "../pages/Shell";

const org = screenOrganization.id;

const plausible: Template = {
  slug: "plausible",
  name: "Plausible",
  tagline: "Simple, privacy-friendly website analytics.",
  category: "analytics",
  categoryTitle: "Analytics",
  version: "3.2.2",
  license: "AGPL-3.0",
  logoUrl: "",
  recommendedMemory: 2 * 2 ** 30,
  links: { website: "https://plausible.io", source: "https://github.com/plausible/analytics" },
  readme: "Plausible shows how many people visit your site.\n\n## Good to know\n\n- Page views are kept in ClickHouse.",
  domains: [{ name: "web", service: "plausible", port: 8000 }],
  needs: [{ name: "db", engine: "postgres", version: "16", about: "Accounts, sites and goals" }],
  variables: [
    { name: "SECRET_KEY_BASE", generate: { kind: "base64" } },
    {
      name: "DISABLE_REGISTRATION",
      ask: {
        label: "Who can register",
        type: "text",
        default: "invite_only",
        options: [
          { value: "invite_only", label: "Only people you invite" },
          { value: "false", label: "Anyone" },
        ],
      },
    },
    { name: "MAILER_EMAIL", ask: { label: "From address", type: "email", group: "Email", optional: true } },
    { name: "SMTP_HOST_ADDR", ask: { label: "SMTP host", type: "text", group: "Email", optional: true } },
    { name: "SMTP_HOST_PORT", ask: { label: "SMTP port", type: "number", group: "Email", optional: true, default: "587" } },
    { name: "SMTP_USER_PWD", ask: { label: "SMTP password", type: "password", group: "Email", optional: true } },
  ],
  services: [
    { name: "plausible", image: "ghcr.io/plausible/community-edition:v3.2.2", about: "The dashboard, and the script your sites load" },
    { name: "plausible_events_db", kind: "clickhouse", image: "clickhouse/clickhouse-server:24.12-alpine", about: "Every page view and event", mounts: [{ volume: "event-data", path: "/var/lib/clickhouse" }] },
  ],
  next: [{ title: "Create the first account", text: "Whoever registers first owns it." }],
};

const forge: Template = {
  slug: "forge",
  name: "Forge",
  tagline: "Code, packages and calls in one place.",
  category: "development",
  categoryTitle: "Development",
  version: "4.1.0",
  license: "MIT",
  logoUrl: "",
  recommendedMemory: 2 ** 30,
  links: { source: "https://example.com/forge" },
  readme: "",
  domains: [
    { name: "web", service: "forge", port: 3000, about: "The site" },
    { name: "packages", service: "packages", port: 80, about: "The package registry" },
  ],
  ports: [
    { name: "ssh", service: "forge", port: 22, protocol: "tcp", prefer: 2222, about: "Git over SSH" },
    { name: "media", service: "calls", port: 10000, protocol: "udp", fixed: true, about: "Video and sound" },
  ],
  variables: [
    { name: "SECRET_KEY", generate: { kind: "base64" } },
    { name: "SERVER_NAME", ask: { label: "Server name", hint: "The end of everyone's address, as in @you:example.com.", type: "text", once: true } },
    {
      name: "LANGUAGE",
      ask: {
        label: "Language",
        type: "text",
        optional: true,
        options: [
          { value: "en", label: "English" },
          { value: "pt", label: "Portuguese" },
        ],
      },
    },
  ],
  services: [
    { name: "forge", image: "ghcr.io/example/forge:4.1.0", about: "The site and its Git server", mounts: [{ volume: "repositories", path: "/data" }] },
    { name: "packages", image: "ghcr.io/example/forge-packages:4.1.0" },
    { name: "calls", image: "ghcr.io/example/forge-calls:4.1.0" },
  ],
};

const GB = 2 ** 30;
const server = (name: string, status: Server["status"], extra: Partial<Server> = {}): Server => ({
  id: `srv_${name}`,
  organizationId: org,
  name,
  status,
  connected: status === "ready",
  securityUpdates: true,
  attempts: 0,
  createdAt: "2026-12-01T10:00:00Z",
  updatedAt: "2026-12-01T10:00:00Z",
  ...extra,
});
const servers: Server[] = [
  server("fra-web-1", "ready", { size: "cx23", ipv4: "203.0.113.10" }),
  server("fra-tools-1", "ready", { size: "cx43", ipv4: "203.0.113.24", sshPort: 22 }),
  server("fra-new-1", "ready", { size: "cx23", ipv4: "203.0.113.31", baseline: [{ item: "docker", want: "on", state: "fixing", since: "2026-12-01T10:00:00Z" }] }),
  server("nyc-old-1", "ready", { ipv4: "203.0.113.40", baseline: [{ item: "docker", want: "on", state: "failed", since: "2026-12-01T10:00:00Z" }] }),
  server("office-nas", "ready", { connected: false }),
  server("lisbon-1", "running"),
];
const reading = (total: number, used: number) => ({ memoryTotal: total * GB, memoryUsed: used * GB }) as ServerMetrics;
const readings = { "srv_fra-web-1": reading(4, 2.9), "srv_fra-tools-1": reading(16, 6.4), "srv_fra-new-1": reading(4, 0.4), "srv_nyc-old-1": reading(2, 0.9) };

const analytics: App = {
  id: "app_analytics",
  organizationId: org,
  serverId: "srv_fra-tools-1",
  name: "Plausible",
  template: "plausible",
  domains: [{ name: "web", host: "203.0.113.24", hostPort: 8000 }],
  ports: [],
  want: "running",
  deploymentId: "dep_analytics",
  createdAt: "2026-12-01T10:00:00Z",
  updatedAt: "2026-12-01T10:00:00Z",
};

const wrong = { name: "", "domains.web.host": "", "domains.web.hostPort": "80000", "answers.MAILER_EMAIL": "marta" };
const portTaken = new ApiError(409, "Some fields need another value.", {
  code: "conflict",
  fields: { "domains.web.hostPort": [{ code: "taken", message: "Another app on this server uses this port." }] },
});
const serverGone = new ApiError(404, "Server not found.", { code: "not_found" });

const catalog: Catalog = { categories: [{ id: "analytics", title: "Analytics" }], templates: [plausible] };
const unreachable = new ApiError(409, "The app catalog couldn't be downloaded. deploykit tries again every minute.");

export function catalogScreens(user: User): Record<string, { page: ReactNode }> {
  const shell = (page: ReactNode) => ({
    page: (
      <ShellView organization={screenOrganization} user={user} current="/catalog">
        {page}
      </ShellView>
    ),
  });
  return {
    catalog: shell(<CatalogView organizationId={org} catalog={catalog} />),
    "catalog-loading": shell(<CatalogView organizationId={org} />),
    "catalog-no-match": shell(<CatalogView organizationId={org} catalog={catalog} query="wiki" />),
    "catalog-error": shell(<CatalogView organizationId={org} loadError={unreachable} />),
    "catalog-app": shell(<CatalogAppView organizationId={org} app={plausible} />),
    install: shell(<InstallView organizationId={org} role="owner" app={plausible} servers={servers} apps={[analytics]} readings={readings} />),
    "install-many": shell(<InstallView organizationId={org} role="owner" app={forge} servers={servers} apps={[analytics]} readings={readings} />),
    "install-errors": shell(
      <InstallView organizationId={org} role="owner" app={plausible} servers={servers} readings={readings} initial={wrong} checked />,
    ),
    "install-refused": shell(<InstallView organizationId={org} role="owner" app={plausible} servers={servers} readings={readings} error={serverGone} />),
    "install-port-taken": shell(<InstallView organizationId={org} role="owner" app={plausible} servers={servers} readings={readings} error={portTaken} />),
    "install-installing": shell(<InstallView organizationId={org} role="owner" app={plausible} servers={servers} readings={readings} installing />),
    "install-no-servers": shell(<InstallView organizationId={org} role="owner" app={plausible} servers={[]} />),
    "install-no-servers-member": shell(<InstallView organizationId={org} role="member" app={plausible} servers={[]} />),
    "install-loading": shell(<InstallView organizationId={org} role="owner" app={plausible} />),
    "catalog-app-loading": shell(<CatalogAppView organizationId={org} />),
    "catalog-app-missing": shell(<CatalogAppView organizationId={org} loadError={new ApiError(404, "The catalog has no app with this name.")} />),
  };
}
