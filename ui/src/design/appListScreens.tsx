import type { ReactNode } from "react";
import { ApiError, type App, type AppProblem, type AppState, type ContainerState, type Server, type TemplateSummary, type User } from "../api";
import { screenOrganization } from "../mocks/data";
import { AppsView } from "../pages/apps/Apps";
import { ShellView } from "../pages/Shell";

const org = screenOrganization.id;
const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();

const server = (name: string, connected = true): Server => ({
  id: `srv_${name}`,
  organizationId: org,
  name,
  status: "ready",
  connected,
  securityUpdates: true,
  attempts: 0,
  createdAt: ago(60 * 1440),
  updatedAt: ago(60 * 1440),
});
const servers = [server("fra-web-1"), server("fra-tools-1"), server("office-nas", false)];

const running = (name: string): ContainerState => ({ name, status: "healthy", ready: true, startedAt: ago(300) });

export const drawnApp = (name: string, template: string, serverId: string, hostPort: number, minutes: number, state?: Partial<AppState>, extra: Partial<App> = {}): App => ({
  id: `app_${name.toLowerCase().replaceAll(" ", "-")}`,
  organizationId: org,
  serverId,
  name,
  template,
  domains: [{ name: "web", host: "203.0.113.24", hostPort }],
  ports: [],
  want: "running",
  deploymentId: "dep_1",
  state: state && { deploymentId: "dep_1", phase: "running", containers: [running(template)], ...state },
  createdAt: ago(minutes),
  updatedAt: ago(minutes),
  ...extra,
});

const portTaken: AppProblem = { code: "port_taken", message: "Another program on the server uses one of the app's ports." };
const unhealthy: AppProblem = { code: "unhealthy", container: "n8n", message: "n8n is running, but its health check fails." };
const timedOut: AppProblem = { code: "timed_out", container: "outline", message: "outline didn't get ready in time." };

const apps: App[] = [
  drawnApp("Site statistics", "plausible", "srv_fra-tools-1", 8000, 41 * 1440, {}, { domains: [{ name: "web", host: "stats.northwind.lan", hostPort: 8000 }] }),
  drawnApp("Uptime Kuma", "uptime-kuma", "srv_fra-tools-1", 3001, 88 * 1440, {}),
  drawnApp("Automations", "n8n", "srv_fra-tools-1", 5678, 64 * 1440, { phase: "degraded", problem: unhealthy }),
  drawnApp("Team wiki", "outline", "srv_fra-web-1", 3000, 12 * 1440, { phase: "failed", problem: timedOut, wentBackTo: [running("outline")] }),
  drawnApp("Gitea", "gitea", "srv_fra-web-1", 3002, 9, { phase: "failed", problem: portTaken }),
  drawnApp("Photos", "immich", "srv_office-nas", 2283, 120 * 1440, {}, { domains: [{ name: "web", host: "nas.northwind.lan", hostPort: 2283 }] }),
  drawnApp("Umami", "umami", "srv_fra-web-1", 3003, 1, { phase: "pulling", containers: [] }),
  drawnApp("Vaultwarden", "vaultwarden", "srv_fra-web-1", 8081, 0),
  drawnApp("Newsletter", "listmonk", "srv_fra-web-1", 9000, 30 * 1440, { phase: "stopped", containers: [] }, { want: "stopped" }),
];

const unreachable = new ApiError(0, "Can't reach deploykit. Check your connection and try again.");
const noTemplates: TemplateSummary[] = [];

export function appListScreens(user: User): Record<string, { page: ReactNode }> {
  const list = (props: Partial<Parameters<typeof AppsView>[0]>) => ({
    page: (
      <ShellView organization={screenOrganization} user={user} current="/apps">
        <AppsView organizationId={org} apps={apps} servers={servers} templates={noTemplates} {...props} />
      </ShellView>
    ),
  });
  return {
    apps: list({}),
    "apps-few": list({ apps: apps.slice(0, 2) }),
    "apps-search": list({ query: "nas" }),
    "apps-no-match": list({ query: "ghost" }),
    "apps-empty": list({ apps: [] }),
    "apps-loading": list({ apps: undefined }),
    "apps-error": list({ apps: undefined, loadError: unreachable }),
  };
}
