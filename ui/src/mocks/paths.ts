import type { SettingsKey } from "../pages/settings/sections";

export function organizationPaths(base: string) {
  return {
    overview: base || "/",
    servers: `${base}/servers`,
    activity: `${base}/activity`,
    settings: `${base}/settings`,
    apps: `${base}/apps`,
    newApp: `${base}/apps/new`,
    catalog: `${base}/catalog`,
    app: (slug: string) => `${base}/apps/${slug}`,
    update: `${base}/apps/analytics/deployments/2.2.0`,
    service: `${base}/apps/analytics/services/plausible_events_db`,
  };
}

export type Paths = ReturnType<typeof organizationPaths>;

export const routePaths = organizationPaths("");

export const mockPages = {
  overview: routePaths.overview,
  "apps-new": routePaths.newApp,
  "app-stack": routePaths.app("analytics"),
  "app-large": routePaths.app("backend"),
  "service-detail": routePaths.service,
  "app-update": routePaths.update,
  "app-stack-not-drawn": `${routePaths.app("analytics")}/*`,
  "app-large-not-drawn": `${routePaths.app("backend")}/*`,
};

export type MockPage = keyof typeof mockPages;

export const mockSettings = ["source", "storage", "notifications"] as const satisfies SettingsKey[];

export type MockSettings = (typeof mockSettings)[number];
