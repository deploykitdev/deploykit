import type { ReactNode } from "react";
import { ApiError, type AgentInfo, type AgentInstall, type Connection, type Provider, type Server, type ServerMetrics, type ServerOptions, type User } from "../api";
import { screenOrganization } from "../mocks/data";
import { NewServerView } from "../pages/servers/NewServer";
import { ServerView } from "../pages/servers/Server";
import { ServersView } from "../pages/servers/Servers";
import type { Usage } from "../pages/servers/useUsage";
import { ShellView } from "../pages/Shell";

const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();
const org = screenOrganization.id;

const providers: Provider[] = [{ name: "hetzner", title: "Hetzner", capabilities: ["servers"], fields: [{ key: "token", secret: true }] }];
const hetzner: Connection = { id: "conn_01mabt5jjjev4rjy9xrjq2nbqg", organizationId: org, provider: "hetzner", name: "Hetzner", createdAt: ago(90 * 1440), updatedAt: ago(90 * 1440) };

const server = (id: string, name: string, minutes: number, s: Partial<Server>): Server => ({
  id: `srv_${id}`,
  organizationId: org,
  connectionId: hetzner.id,
  name,
  region: "fsn1",
  size: "cx23",
  status: "ready",
  connected: true,
  attempts: 0,
  createdAt: ago(minutes),
  updatedAt: ago(minutes),
  ...s,
});

const web1 = server("01mabt5jjjev4rjy9xrjq2nbq1", "web-1", 40 * 1440, {
  ipv4: "203.0.113.10",
  ipv6: "2001:db8:1c00::1",
  sshPort: 22,
  connectedAt: ago(3 * 1440 + 200),
  via: "direct",
  agentVersion: "0.4.1",
  carriers: [
    { carrier: "direct", available: true },
    { carrier: "ssh", available: true },
  ],
});
const db1 = server("01mabt5jjjev4rjy9xrjq2nbq2", "db-1", 12 * 1440, {
  connectionId: undefined,
  region: undefined,
  size: undefined,
  ipv4: "198.51.100.24",
  sshPort: 2222,
  listenPort: 8722,
  connected: false,
  via: "ssh",
  agentVersion: "0.4.1",
  carriers: [
    { carrier: "direct", available: false, problem: { code: "conflict", message: "The agent can't reach deploykit's address." } },
    { carrier: "ssh", available: false, problem: { code: "conflict", message: "The server refused the connection on port 2222." } },
    { carrier: "listen", available: false, problem: { code: "conflict", message: "Nothing answered on port 8722 within 10 seconds." } },
  ],
});
const web2 = server("01mabt5jjjev4rjy9xrjq2nbq3", "web-2", 18, { status: "running", connected: false, ipv4: "203.0.113.11", sshPort: 22, joinExpiresAt: ago(-1440) });
const web3 = server("01mabt5jjjev4rjy9xrjq2nbq4", "web-3", 2, { status: "running", connected: false, ipv4: "203.0.113.12", sshPort: 22, joinExpiresAt: ago(-1440) });
const edge1 = server("01mabt5jjjev4rjy9xrjq2nbq5", "edge-1", 3, {
  connectionId: undefined,
  region: undefined,
  size: undefined,
  status: "running",
  connected: false,
  joinExpiresAt: ago(-1437),
});
const failed = server("01mabt5jjjev4rjy9xrjq2nbq6", "worker-1", 30, {
  status: "failed",
  connected: false,
  region: "hel1",
  size: "cax11",
  problem: { code: "conflict", message: "Hetzner has no cax11 left in Helsinki right now." },
});
const servers = [web1, db1, web2, web3, edge1, failed];

const join = "dkj_01mabt5jjjev4rjy9xrjq2nbq5.Q7ZA5JQ2W7XMBR4TNVK3HC6YDPN4BD";
const install: AgentInstall = {
  join,
  args: ["--join", join],
  oneLiner: `curl -fsSL https://deploykit.example.com/agent/v1/install.sh | sudo sh -s -- --join ${join}`,
  offlineOneLiner: `echo IyEvYmluL3NoCiMgSW5zdGFsbHMgZGVwbG95a2l0J3MgYWdlbnQuCnNldCAtZXUKdW1hc2sgMDc3CmpvaW49IiIKZm9yIGFyZzsgZG8KICBjYXNlICIkYXJnIiBpbgogICAgLS1qb2luPSopIGpvaW49IiR7YXJnIy0tam9pbj19IiA7OwogIGVzYWMKZG9uZQ== | base64 -d | sudo sh -s -- --join ${join}`,
  cloudInit: `#cloud-config\nwrite_files:\n  - path: /run/deploykit/install.sh\n    permissions: "0700"\n    encoding: b64\n    content: IyEvYmluL3NoCiMgSW5zdGFsbHMgZGVwbG95a2l0J3MgYWdlbnQuCnNldCAtZXUK\nruncmd:\n  - [/run/deploykit/install.sh, --join, ${join}]\n`,
};
const offline: AgentInstall = { ...install, oneLiner: undefined };

const info: AgentInfo = {
  hostname: "web-1",
  os: "Ubuntu 24.04.3 LTS",
  kernel: "6.8.0-71-generic",
  arch: "amd64",
  agentVersion: "0.4.1",
  protocol: 1,
  docker: "28.5.1",
  carriers: web1.carriers ?? [],
};
const GB = 1024 ** 3;
const wave = (i: number) => Math.sin(i / 7) * 0.4 + Math.sin(i * 1.9) * 0.3 + (i % 23 === 0 ? 1.4 : 0);
const reading = (minutes: number, i: number, diskGB: number): ServerMetrics => {
  const cpu = 0.19 + wave(i) * 0.05;
  const inbound = 1_100_000 + wave(i) * 260_000;
  const outbound = 3_100_000 + wave(i + 5) * 700_000;
  return {
    time: ago(minutes),
    samples: 1,
    cores: 2,
    cpu,
    cpuPeak: cpu + 0.04,
    memoryUsed: 2.3 * GB,
    memoryPeak: 2.4 * GB,
    memoryTotal: 3.73 * GB,
    diskUsed: diskGB * GB,
    diskTotal: 37.4 * GB,
    networkInPerSecond: inbound,
    networkInPerSecondPeak: inbound,
    networkOutPerSecond: outbound,
    networkOutPerSecondPeak: outbound,
  };
};
const week = Array.from({ length: 168 }, (_, i) => reading((168 - i) * 60, i, 18 + i * 0.03));
const liveReadings = Array.from({ length: 60 }, (_, i) => reading((59 - i) / 30, i, 23)).map((r) => ({ ...r, cpuPeak: r.cpu }));
const usage: Usage = { readings: liveReadings, period: "live", updating: true, week, clockOffsetSeconds: 0 };
const dayReadings = Array.from({ length: 1440 }, (_, i) => reading(1440 - i + 200, i, 31.2));
const stoppedUsage: Usage = { readings: dayReadings, period: "day", updating: false };

const unreachable = new ApiError(0, "Can't reach deploykit. Check your connection and try again.");

const release = { url: "https://deploykit.example.com", version: "0.5.0" };

const options: ServerOptions = {
  currency: "EUR",
  regions: [
    { id: "fsn1", name: "Falkenstein", country: "DE" },
    { id: "nbg1", name: "Nuremberg", country: "DE" },
    { id: "hel1", name: "Helsinki", country: "FI" },
  ],
  sizes: [
    { id: "cx23", arch: "amd64", cpus: 2, memoryMb: 4096, diskGb: 40, regions: ["fsn1", "nbg1", "hel1"].map((region) => ({ region, monthlyPrice: "3.49" })) },
    { id: "cx33", arch: "amd64", cpus: 4, memoryMb: 8192, diskGb: 80, regions: ["fsn1", "nbg1", "hel1"].map((region) => ({ region, monthlyPrice: "5.49" })) },
    { id: "cax11", arch: "arm64", cpus: 2, memoryMb: 4096, diskGb: 40, regions: ["fsn1", "nbg1"].map((region) => ({ region, monthlyPrice: "3.79" })) },
  ],
};

export function serverScreens(user: User): Record<string, { page: ReactNode; values?: Record<string, string> }> {
  const shell = (page: ReactNode) => (
    <ShellView organization={screenOrganization} user={user} current="/servers">
      {page}
    </ShellView>
  );
  const list = (props: Partial<Parameters<typeof ServersView>[0]> = {}) =>
    shell(<ServersView organizationId={org} role="owner" servers={servers} connections={[hetzner]} providers={providers} agentUrl="" {...props} />);
  const page = (props: Partial<Parameters<typeof ServerView>[0]>) => shell(<ServerView organizationId={org} role="owner" connection={hetzner} providers={providers} release={release} servers={servers} {...props} />);
  const fresh = (props: Partial<Parameters<typeof NewServerView>[0]>) =>
    shell(<NewServerView organizationId={org} role="owner" connections={[hetzner]} providers={providers} servers={servers} options={options} release={release} {...props} />);
  return {
    "server-list": { page: list() },
    "server-list-empty": { page: list({ servers: [], connections: [] }) },
    "server-list-remove-own": { page: list({ confirming: { server: db1, action: "delete" } }) },
    "server-new-provider": { page: fresh({}) },
    "server-new-provider-ssh": { page: fresh({ release: { url: "", version: "0.5.0" } }) },
    "server-new-own": { page: fresh({ kind: "own" }) },
    "server-new-own-advanced": {
      page: fresh({ kind: "own", bringValues: { name: "edge-1", address: "198.51.100.24", advanced: true, sshPort: "2222", listen: true } }),
    },
    "server-new-own-refused": {
      page: fresh({
        kind: "own",
        bringValues: { name: "edge-1", address: "198.51.100.300" },
        error: new ApiError(400, "Check the fields below.", {
          code: "invalid",
          fields: { address: [{ code: "invalid", message: "Enter an IPv4 or IPv6 address, such as 203.0.113.10." }] },
        }),
      }),
    },
    "server-new-own-no-provider": { page: fresh({ connections: [], kind: "provider" }) },
    "server-install": { page: page({ server: edge1, connection: undefined, install }) },
    "server-install-offline": { page: page({ server: edge1, connection: undefined, install: offline }) },
    "server-install-reload": { page: page({ server: edge1, connection: undefined }) },
    "server-install-expired": { page: page({ server: { ...edge1, joinExpiresAt: ago(5) }, connection: undefined, install }) },
    "server-joined": {
      page: page({ server: { ...edge1, status: "ready", connected: true, via: "direct", agentVersion: "0.5.0", connectedAt: ago(0.2) }, connection: undefined, joined: true }),
    },
    "server-ready": { page: page({ server: web1, agent: { info }, usage }) },
    "server-ready-member": { page: page({ server: web1, agent: { info }, role: "member", usage }) },
    "server-agent": { page: page({ place: "agent", server: web1, agent: { info } }) },
    "server-agent-disconnected": { page: page({ place: "agent", server: db1, connection: undefined }) },
    "server-disconnected": { page: page({ server: db1, connection: undefined, usage: stoppedUsage }) },
    "server-usage-loading": { page: page({ server: web1, agent: { info } }) },
    "server-usage-none": { page: page({ server: db1, connection: undefined, usage: { readings: [], period: "week", updating: false } }) },
    "server-usage-paused": { page: page({ server: web1, agent: { info }, usage: { ...usage, updating: false, error: unreachable, retry: { retryIn: 5, downFor: 8, retryNow: () => {} } } }) },
    "server-usage-stopped": { page: page({ server: web1, agent: { info }, usage: { ...usage, updating: false, error: unreachable, retry: { retryIn: 20, downFor: 75, retryNow: () => {} } } }) },
    "server-clock-wrong": { page: page({ server: web1, agent: { info }, usage: { ...usage, clockOffsetSeconds: -3 * 3600 } }) },
    "server-upgrade-failed": { page: page({ server: { ...web1, failedAgentVersion: release.version }, agent: { info }, usage }) },
    "server-installing": { page: page({ server: web3 }) },
    "server-overdue": { page: page({ server: web2 }) },
    "server-overdue-reissue": { page: page({ server: web2, confirming: { server: web2, action: "reissue" } }) },
    "server-reissue": { page: page({ server: web1, agent: { info }, confirming: { server: web1, action: "reissue" }, usage }) },
    "server-remove-own": { page: page({ server: db1, connection: undefined, confirming: { server: db1, action: "delete" } }) },
    "server-not-found": { page: page({ notFound: true }) },
  };
}
