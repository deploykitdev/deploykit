import type { ReactNode } from "react";
import type { App, AppLogLine, AppState, ContainerState, Deployment, Server, Template, User } from "../api";
import { screenOrganization } from "../mocks/data";
import { AppView, type AppViewProps } from "../pages/apps/AppPage";
import { ShellView } from "../pages/Shell";

const org = screenOrganization.id;
const ago = (seconds: number) => new Date(Date.now() - seconds * 1000).toISOString();
const day = 86_400;

const web1: Server = { id: "srv_1", organizationId: org, name: "fra-web-1", status: "ready", connected: true, ipv4: "203.0.113.10", securityUpdates: true, attempts: 0, createdAt: ago(40 * day), updatedAt: ago(40 * day) };
const away: Server = { ...web1, connected: false };

const app = (state: Partial<AppState> | undefined, a: Partial<App> = {}): App => ({
  id: "app_1",
  organizationId: org,
  serverId: web1.id,
  name: "Plausible",
  template: "plausible",
  domains: [{ name: "web", host: "203.0.113.10", hostPort: 8000 }],
  ports: [],
  want: "running",
  deploymentId: "dep_1",
  state: state && { deploymentId: "dep_1", phase: "running", containers: [], ...state },
  createdAt: ago(12 * day),
  updatedAt: ago(12 * day),
  ...a,
});
const deployment = (d: Partial<Deployment> = {}): Deployment => ({ id: "dep_1", appId: "app_1", version: "3.2.2", domains: [{ name: "web", host: "203.0.113.10", hostPort: 8000 }], ports: [], status: "succeeded", hasPlan: true, createdAt: ago(12 * day), ...d });
const underWay = (seconds: number) => ({ deployment: deployment({ status: "in_progress", createdAt: ago(seconds) }), made: { createdAt: ago(seconds) } });

const template = {
  slug: "plausible",
  name: "Plausible",
  logoUrl: "",
} as Template;

const up = (name: string, c: Partial<ContainerState> = {}): ContainerState => ({ name, status: "healthy", ready: true, startedAt: ago(3 * day), ...c });
const waiting = (name: string, c: Partial<ContainerState> = {}): ContainerState => ({ name, status: "waiting", ready: false, ...c });
const migration = { name: "plausible_migrate", runOnce: true, status: "exited", ready: true, exitCode: 0, startedAt: ago(3 * day) } satisfies ContainerState;
const running = [up("plausible", { restarts: 2 }), up("plausible_db"), up("plausible_events_db"), migration];

const line = (seconds: number, container: string, text: string): AppLogLine => ({ time: ago(seconds), container, text });
const lines = [
  line(64, "plausible_db", "LOG:  database system is ready to accept connections"),
  line(61, "plausible_events_db", "Logging information to /var/log/clickhouse-server/clickhouse-server.log"),
  line(58, "plausible_migrate", "Loading plausible.."),
  line(55, "plausible_migrate", "Migrations successful!"),
  line(51, "plausible", "\u001b[32m[info]\u001b[0m Running PlausibleWeb.Endpoint with Bandit 1.8.0 at 0.0.0.0:8000 (http)"),
  line(48, "plausible", "[info] Access PlausibleWeb.Endpoint at http://203.0.113.10:8000"),
  line(12, "plausible", "[info] GET /register"),
  line(11, "plausible", "[info] Sent 200 in 34ms"),
];
const steps = [
  { title: "Create the first account", text: "Whoever registers first owns it.", open: "http://203.0.113.10:8000" },
  { title: "Add your site", text: "Plausible gives you one script to put in its pages." },
];

const installing = underWay(38);
const starting = underWay(94);
const failed = underWay(140);

export function appScreens(user: User): Record<string, { page: ReactNode }> {
  const screen = (props: Partial<AppViewProps>) => ({
    page: (
      <ShellView organization={screenOrganization} user={user} current="/apps">
        <AppView organizationId={org} role="owner" server={web1} deployments={[deployment()]} template={template} steps={steps} settings={{ template: { domains: [], ports: [] } }} logs={{ lines }} {...props} />
      </ShellView>
    ),
  });
  return {
    "app-running": screen({ app: app({ containers: running }) }),
    "app-installing": screen({
      app: app({ phase: "pulling", containers: running.map((c) => waiting(c.name, { runOnce: c.runOnce })) }, installing.made),
      deployments: [installing.deployment],
      logs: { lines: [] },
    }),
    "app-pull-retried": screen({
      app: app(
        {
          phase: "pulling",
          containers: running.map((c) => waiting(c.name, { runOnce: c.runOnce })),
          problem: { code: "pull_failed", message: "One of the app's images couldn't be downloaded.", output: "Get \"https://ghcr.io/v2/\": dial tcp: lookup ghcr.io: i/o timeout" },
        },
        installing.made,
      ),
      deployments: [installing.deployment],
      logs: { lines: [] },
    }),
    "app-starting": screen({
      app: app({ phase: "starting", containers: [waiting("plausible"), up("plausible_db", { startedAt: ago(20) }), waiting("plausible_events_db", { status: "starting" }), waiting("plausible_migrate", { runOnce: true })] }, starting.made),
      deployments: [starting.deployment],
      logs: { lines: lines.slice(0, 2) },
    }),
    "app-failed": screen({
      app: app(
        {
          phase: "failed",
          containers: [waiting("plausible", { status: "created" }), up("plausible_db", { startedAt: ago(120) }), up("plausible_events_db", { startedAt: ago(120) }), { ...migration, startedAt: ago(100) }],
          problem: {
            code: "port_taken",
            message: "Another program on the server uses one of the app's ports.",
            container: "plausible",
            output: "driver failed programming external connectivity on endpoint plausible (6f2c0f6b2f): failed to bind host port for 0.0.0.0:8000:172.18.0.4:8000/tcp: address already in use",
          },
        },
        failed.made,
      ),
      deployments: [deployment({ status: "failed", createdAt: ago(140) })],
      logs: { lines: lines.slice(0, 4) },
    }),
    "app-went-back": screen({
      app: app({
        phase: "failed",
        problem: { code: "exited", message: "plausible_migrate ended with code 1.", container: "plausible_migrate" },
        containers: [waiting("plausible"), up("plausible_db"), up("plausible_events_db"), { ...migration, ready: false, exitCode: 1, startedAt: ago(390) }],
        wentBackTo: running.slice(0, 3),
      }),
      deployments: [deployment({ status: "failed", createdAt: ago(400) })],
    }),
    "app-stopped": screen({ app: app({ phase: "stopped" }, { want: "stopped" }) }),
    "app-disconnected": screen({ app: app({ containers: running }), server: away }),
    "app-waiting-for-server": screen({ app: app(undefined, installing.made), server: away, deployments: [installing.deployment], logs: {} }),
    "app-removing": screen({ app: app({ phase: "removing" }, { want: "removed" }) }),
    "app-removing-disconnected": screen({ app: app({ containers: running }, { want: "removed" }), server: away, logs: {} }),
    "app-secrets": screen({
      app: app({ containers: [up("minio")] }, { name: "MinIO", template: "minio", domains: [{ name: "api", host: "203.0.113.10", hostPort: 9000 }, { name: "console", host: "203.0.113.10", hostPort: 9001 }], ports: [{ name: "sftp", protocol: "tcp", hostPort: 8022 }] }),
      template: "gone",
      steps: [{ title: "Log in", text: "The user is admin.", open: "http://203.0.113.10:9001", show: [{ name: "ROOT_PASSWORD", value: "tV7qk2ZrX9mLw4NcP8sB" }] }],
      logs: { lines: [line(30, "minio", "API: http://172.18.0.2:9000  http://127.0.0.1:9000")] },
    }),
    "app-stop": screen({ app: app({ containers: running }), confirming: "stop" }),
    "app-change-address": screen({ app: app({ containers: running }), confirming: "address" }),
    "app-remove": screen({ app: app({ containers: running }), confirming: "remove" }),
    "app-forget": screen({ app: app({ containers: running }, { want: "removed" }), server: away, confirming: "forget" }),
    "app-not-found": screen({ notFound: true }),
    "app-loading": screen({}),
  };
}
