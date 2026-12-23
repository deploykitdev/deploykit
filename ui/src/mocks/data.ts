// The world every apps screen draws from, so the catalog, the install and the
// running apps tell one consistent story.

export const at = (h: number, m: number, s = 0) => new Date(2026, 11, 16, h, m, s);
export const daysAgo = (d: number, h = 10, m = 0) => new Date(2026, 11, 16 - d, h, m);

/** The fixed moment every page shows, so its times never drift. */
export const now = at(13, 4);

export const team = { name: "Northwind", slug: "northwind" };

export type Server = {
  name: string;
  region: string;
  size: string;
  memoryMB: number;
  memoryUsedMB: number;
  diskGB: number;
  diskUsedGB: number;
  /** Percent of all its cores, averaged over the last five minutes. */
  cpu: number;
  address: string;
};

export const servers: Server[] = [
  { name: "fra-web-1", region: "Falkenstein, Hetzner", size: "4 vCPU, 8 GB", memoryMB: 8192, memoryUsedMB: 5243, diskGB: 160, diskUsedGB: 131, cpu: 23, address: "203.0.113.42" },
  { name: "fra-web-2", region: "Falkenstein, Hetzner", size: "4 vCPU, 8 GB", memoryMB: 8192, memoryUsedMB: 4710, diskGB: 160, diskUsedGB: 74, cpu: 12, address: "203.0.113.43" },
  { name: "fra-tools-1", region: "Falkenstein, Hetzner", size: "8 vCPU, 16 GB", memoryMB: 16384, memoryUsedMB: 6820, diskGB: 320, diskUsedGB: 96, cpu: 18, address: "203.0.113.51" },
];

export type Role = "web" | "worker" | "database" | "cache" | "storage" | "internal";

export type ServiceState = "running" | "starting" | "unhealthy" | "restarting" | "stopped";

export type Volume = { name: string; mount: string; sizeGB: number; backup?: Date };

export type Service = {
  name: string;
  image: string;
  tag: string;
  role: Role;
  state: ServiceState;
  cpu: number; // percent of one core
  memoryMB: number;
  memoryLimitMB?: number;
  port?: number; // the port it listens on inside the app's network
  domain?: string; // set only for services reachable from the internet
  volumes?: Volume[];
  dependsOn?: string[];
  restarts?: number; // in the last 24 hours
  started: Date;
};

export type Source =
  | { kind: "catalog"; template: string; version: string; latest?: string }
  | { kind: "git"; repo: string; branch: string; commit: string }
  | { kind: "image"; image: string };

export type App = {
  slug: string;
  name: string;
  source: Source;
  server: string;
  domain?: string;
  services: Service[];
  created: Date;
};

export const plausible: App = {
  slug: "analytics",
  name: "Plausible",
  source: { kind: "catalog", template: "plausible", version: "2.1.4", latest: "2.2.0" },
  server: "fra-tools-1",
  domain: "analytics.northwind.dev",
  created: daysAgo(41),
  services: [
    {
      name: "plausible", image: "ghcr.io/plausible/community-edition", tag: "v2.1.4", role: "web", state: "running",
      cpu: 3.2, memoryMB: 412, memoryLimitMB: 1024, port: 8000, domain: "analytics.northwind.dev",
      dependsOn: ["plausible_db", "plausible_events_db"], restarts: 0, started: daysAgo(6, 9, 12),
    },
    {
      name: "plausible_db", image: "postgres", tag: "16-alpine", role: "database", state: "running",
      cpu: 0.4, memoryMB: 96, memoryLimitMB: 512, port: 5432,
      volumes: [{ name: "db-data", mount: "/var/lib/postgresql/data", sizeGB: 0.3, backup: at(3, 0) }],
      restarts: 0, started: daysAgo(6, 9, 11),
    },
    {
      name: "plausible_events_db", image: "clickhouse/clickhouse-server", tag: "24.3.3.102-alpine", role: "database", state: "running",
      cpu: 7.8, memoryMB: 1840, memoryLimitMB: 2048, port: 8123,
      volumes: [
        { name: "event-data", mount: "/var/lib/clickhouse", sizeGB: 18.6, backup: at(3, 0) },
        { name: "event-logs", mount: "/var/log/clickhouse-server", sizeGB: 1.1 },
      ],
      restarts: 0, started: daysAgo(6, 9, 11),
    },
  ],
};

export const uptimeKuma: App = {
  slug: "status",
  name: "Uptime Kuma",
  source: { kind: "catalog", template: "uptime-kuma", version: "1.23.16" },
  server: "fra-tools-1",
  domain: "status.northwind.dev",
  created: daysAgo(88),
  services: [
    {
      name: "uptime-kuma", image: "louislam/uptime-kuma", tag: "1.23.16", role: "web", state: "running",
      cpu: 1.1, memoryMB: 138, memoryLimitMB: 512, port: 3001, domain: "status.northwind.dev",
      volumes: [{ name: "data", mount: "/app/data", sizeGB: 0.4, backup: at(3, 0) }],
      restarts: 0, started: daysAgo(19, 14, 2),
    },
  ],
};

export const supabase: App = {
  slug: "backend",
  name: "Supabase",
  source: { kind: "catalog", template: "supabase", version: "2026.11.24" },
  server: "fra-tools-1",
  domain: "backend.northwind.dev",
  created: daysAgo(12),
  services: [
    { name: "kong", image: "kong", tag: "2.8.1", role: "web", state: "running", cpu: 0.9, memoryMB: 182, port: 8000, domain: "backend.northwind.dev", dependsOn: ["auth", "rest", "realtime", "storage", "meta", "functions"], started: daysAgo(2, 8, 40) },
    { name: "studio", image: "supabase/studio", tag: "2026.11.24", role: "web", state: "running", cpu: 0.6, memoryMB: 214, port: 3000, domain: "studio.backend.northwind.dev", dependsOn: ["meta", "analytics"], started: daysAgo(2, 8, 41) },
    { name: "auth", image: "supabase/gotrue", tag: "v2.177.0", role: "internal", state: "running", cpu: 0.3, memoryMB: 34, port: 9999, dependsOn: ["db"], started: daysAgo(2, 8, 40) },
    { name: "rest", image: "postgrest/postgrest", tag: "v12.2.12", role: "internal", state: "running", cpu: 0.5, memoryMB: 41, port: 3000, dependsOn: ["db"], started: daysAgo(2, 8, 40) },
    { name: "realtime", image: "supabase/realtime", tag: "v2.34.47", role: "internal", state: "unhealthy", cpu: 0.1, memoryMB: 162, port: 4000, dependsOn: ["db"], restarts: 6, started: at(12, 51) },
    { name: "storage", image: "supabase/storage-api", tag: "v1.25.7", role: "internal", state: "running", cpu: 0.2, memoryMB: 88, port: 5000, dependsOn: ["db", "rest", "imgproxy"], volumes: [{ name: "storage-data", mount: "/var/lib/storage", sizeGB: 6.2, backup: at(3, 0) }], started: daysAgo(2, 8, 40) },
    { name: "imgproxy", image: "darthsim/imgproxy", tag: "v3.8.0", role: "internal", state: "running", cpu: 0.1, memoryMB: 52, port: 5001, started: daysAgo(2, 8, 39) },
    { name: "meta", image: "supabase/postgres-meta", tag: "v0.91.0", role: "internal", state: "running", cpu: 0.2, memoryMB: 71, port: 8080, dependsOn: ["db"], started: daysAgo(2, 8, 40) },
    { name: "functions", image: "supabase/edge-runtime", tag: "v1.69.6", role: "worker", state: "running", cpu: 0.4, memoryMB: 120, port: 9000, dependsOn: ["analytics"], started: daysAgo(2, 8, 40) },
    { name: "analytics", image: "supabase/logflare", tag: "1.14.2", role: "internal", state: "running", cpu: 2.1, memoryMB: 498, port: 4000, dependsOn: ["db"], started: daysAgo(2, 8, 39) },
    { name: "db", image: "supabase/postgres", tag: "15.8.1.060", role: "database", state: "running", cpu: 4.6, memoryMB: 612, port: 5432, volumes: [{ name: "db-data", mount: "/var/lib/postgresql/data", sizeGB: 3.8, backup: at(3, 0) }], started: daysAgo(2, 8, 38) },
    { name: "vector", image: "timberio/vector", tag: "0.28.1-alpine", role: "internal", state: "running", cpu: 0.7, memoryMB: 64, port: 9001, started: daysAgo(2, 8, 38) },
    { name: "supavisor", image: "supabase/supavisor", tag: "2.5.7", role: "internal", state: "running", cpu: 0.3, memoryMB: 118, port: 6543, dependsOn: ["db"], started: daysAgo(2, 8, 40) },
  ],
};

export const storefront: App = {
  slug: "storefront",
  name: "storefront",
  source: { kind: "git", repo: "northwind/storefront", branch: "main", commit: "8f2c1ab" },
  server: "fra-web-1",
  domain: "shop.northwind.dev",
  created: daysAgo(210),
  services: [
    { name: "web", image: "storefront", tag: "218", role: "web", state: "running", cpu: 12.4, memoryMB: 386, memoryLimitMB: 1024, port: 8080, domain: "shop.northwind.dev", dependsOn: ["redis"], started: at(13, 0, 1) },
    { name: "queue", image: "storefront", tag: "218", role: "worker", state: "running", cpu: 2.3, memoryMB: 142, dependsOn: ["redis"], started: at(13, 0, 1) },
    { name: "scheduler", image: "storefront", tag: "218", role: "worker", state: "running", cpu: 0.1, memoryMB: 61, started: at(13, 0, 1) },
    { name: "redis", image: "redis", tag: "7.4-alpine", role: "cache", state: "running", cpu: 0.6, memoryMB: 48, port: 6379, volumes: [{ name: "redis-data", mount: "/data", sizeGB: 0.1 }], started: daysAgo(30) },
  ],
};

export const apps: App[] = [
  storefront,
  { slug: "api", name: "api", source: { kind: "git", repo: "northwind/api", branch: "main", commit: "c41e09d" }, server: "fra-web-2", domain: "api.northwind.dev", created: daysAgo(180), services: [] },
  { slug: "docs", name: "docs", source: { kind: "git", repo: "northwind/docs", branch: "main", commit: "2b7d5f0" }, server: "fra-web-2", domain: "docs.northwind.dev", created: daysAgo(150), services: [] },
  plausible,
  supabase,
  uptimeKuma,
  { slug: "automations", name: "n8n", source: { kind: "catalog", template: "n8n", version: "1.98.2" }, server: "fra-tools-1", domain: "flows.northwind.dev", created: daysAgo(64), services: [] },
  { slug: "metabase", name: "Metabase", source: { kind: "image", image: "metabase/metabase:v0.55.4" }, server: "fra-tools-1", domain: "bi.northwind.dev", created: daysAgo(23), services: [] },
];

export type Category = "Analytics" | "Automation" | "Backend" | "CMS" | "Developer tools" | "Monitoring" | "Storage" | "Communication" | "Security";

export type TemplateService = { name: string; image: string; tag: string; role: Role };

export type Template = {
  slug: string;
  name: string;
  tagline: string;
  category: Category;
  version: string;
  license: string;
  minMemoryMB: number;
  services: TemplateService[];
  installs?: number; // installs on this deploykit, not a popularity claim
};

const svc = (name: string, image: string, tag: string, role: Role): TemplateService => ({ name, image, tag, role });
const pg = svc("db", "postgres", "16-alpine", "database");
const redis = svc("redis", "redis", "7.4-alpine", "cache");

export const templates: Template[] = [
  {
    slug: "plausible", name: "Plausible", tagline: "Privacy-friendly web analytics, without cookies.", category: "Analytics", version: "2.2.0", license: "AGPL-3.0", minMemoryMB: 2048,
    services: [svc("plausible", "ghcr.io/plausible/community-edition", "v2.2.0", "web"), svc("plausible_db", "postgres", "16-alpine", "database"), svc("plausible_events_db", "clickhouse/clickhouse-server", "24.3.3.102-alpine", "database")],
  },
  { slug: "umami", name: "Umami", tagline: "Simple, fast website analytics.", category: "Analytics", version: "2.18.1", license: "MIT", minMemoryMB: 512, services: [svc("umami", "ghcr.io/umami-software/umami", "postgresql-v2.18.1", "web"), pg] },
  { slug: "uptime-kuma", name: "Uptime Kuma", tagline: "Monitor sites and services, with a public status page.", category: "Monitoring", version: "1.23.16", license: "MIT", minMemoryMB: 256, services: [svc("uptime-kuma", "louislam/uptime-kuma", "1.23.16", "web")] },
  { slug: "n8n", name: "n8n", tagline: "Workflow automation you can code or click.", category: "Automation", version: "1.98.2", license: "Sustainable Use", minMemoryMB: 1024, services: [svc("n8n", "n8nio/n8n", "1.98.2", "web"), pg] },
  { slug: "ghost", name: "Ghost", tagline: "Publishing and newsletters for independent writers.", category: "CMS", version: "5.130.2", license: "MIT", minMemoryMB: 1024, services: [svc("ghost", "ghost", "5.130.2-alpine", "web"), svc("db", "mysql", "8.4", "database")] },
  { slug: "outline", name: "Outline", tagline: "A fast wiki and knowledge base for your team.", category: "Developer tools", version: "0.85.1", license: "BSL-1.1", minMemoryMB: 1024, services: [svc("outline", "outlinewiki/outline", "0.85.1", "web"), pg, redis] },
  { slug: "gitea", name: "Gitea", tagline: "Lightweight Git hosting with code review and CI.", category: "Developer tools", version: "1.24.3", license: "MIT", minMemoryMB: 512, services: [svc("gitea", "gitea/gitea", "1.24.3-rootless", "web"), pg] },
  { slug: "minio", name: "MinIO", tagline: "S3-compatible object storage.", category: "Storage", version: "2025-07-23", license: "AGPL-3.0", minMemoryMB: 1024, services: [svc("minio", "minio/minio", "RELEASE.2025-07-23T15-54-02Z", "storage")] },
  { slug: "vaultwarden", name: "Vaultwarden", tagline: "A password manager server, compatible with Bitwarden clients.", category: "Security", version: "1.34.1", license: "AGPL-3.0", minMemoryMB: 128, services: [svc("vaultwarden", "vaultwarden/server", "1.34.1-alpine", "web")] },
  { slug: "immich", name: "Immich", tagline: "Photo and video backup, on your own storage.", category: "Storage", version: "1.136.0", license: "AGPL-3.0", minMemoryMB: 4096, services: [svc("server", "ghcr.io/immich-app/immich-server", "v1.136.0", "web"), svc("machine-learning", "ghcr.io/immich-app/immich-machine-learning", "v1.136.0", "worker"), svc("database", "ghcr.io/immich-app/postgres", "14-vectorchord0.4.3", "database"), redis] },
  { slug: "listmonk", name: "listmonk", tagline: "Newsletters and mailing lists, with a fast dashboard.", category: "Communication", version: "5.0.3", license: "AGPL-3.0", minMemoryMB: 256, services: [svc("listmonk", "listmonk/listmonk", "v5.0.3", "web"), pg] },
  { slug: "grafana", name: "Grafana", tagline: "Dashboards for metrics, logs and traces.", category: "Monitoring", version: "12.1.0", license: "AGPL-3.0", minMemoryMB: 512, services: [svc("grafana", "grafana/grafana-oss", "12.1.0", "web")] },
  {
    slug: "supabase", name: "Supabase", tagline: "Postgres with auth, storage, realtime and an API.", category: "Backend", version: "2026.11.24", license: "Apache-2.0", minMemoryMB: 4096,
    services: supabase.services.map((s) => svc(s.name, s.image, s.tag, s.role)),
  },
  {
    slug: "penpot", name: "Penpot", tagline: "Open-source design and prototyping.", category: "Developer tools", version: "2.8.1", license: "MPL-2.0", minMemoryMB: 4096,
    services: [svc("frontend", "penpotapp/frontend", "2.8.1", "web"), svc("backend", "penpotapp/backend", "2.8.1", "internal"), svc("exporter", "penpotapp/exporter", "2.8.1", "worker"), pg, svc("valkey", "valkey/valkey", "8.1", "cache")],
  },
];

export const screenOrganization = { id: "", name: "Northwind" };
