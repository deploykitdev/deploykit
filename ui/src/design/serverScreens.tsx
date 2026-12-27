import type { ReactNode } from "react";
import { ApiError, type AgentInfo, type AgentInstall, type BaselineReport, type Connection, type Network, type PeerState, type Provider, type Server, type ServerMetrics, type ServerOptions, type Upkeep, type User } from "../api";
import { screenOrganization } from "../mocks/data";
import { NewServerView } from "../pages/servers/NewServer";
import { ServerView } from "../pages/servers/Server";
import { ServersView } from "../pages/servers/Servers";
import type { UpdatesRun } from "../pages/servers/useUpkeep";
import type { Usage } from "../pages/servers/useUsage";
import { ShellView } from "../pages/Shell";
import { drawnApp } from "./appListScreens";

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
  securityUpdates: true,
  createdAt: ago(minutes),
  updatedAt: ago(minutes),
  ...s,
});

const kept = (item: BaselineReport["item"], r: Partial<BaselineReport> = {}): BaselineReport => ({ item, want: "on", state: "ok", since: ago(3 * 1440), ...r });
const inOrder = [kept("docker"), kept("security_updates"), kept("time_sync")];
const settingUp = [kept("docker", { state: "fixing" })];
const withoutApt = [kept("docker"), kept("security_updates", { state: "unsupported" }), kept("time_sync")];
const dockerFailure = `Err:3 https://download.docker.com/linux/ubuntu noble InRelease
  Could not resolve 'download.docker.com'
E: Unable to fetch some archives, maybe run apt-get update or try with --fix-missing?
`;
const dockerFailed = [
  kept("docker", { state: "failed", problem: { code: "install_failed", message: "The server couldn't install it." }, output: dockerFailure, nextAttemptAt: ago(-16) }),
  kept("security_updates", { want: "off" }),
  kept("time_sync", { state: "not_needed" }),
];

const web1 = server("01mabt5jjjev4rjy9xrjq2nbq1", "web-1", 40 * 1440, {
  ipv4: "203.0.113.10",
  ipv6: "2001:db8:1c00::1",
  sshPort: 22,
  connectedAt: ago(3 * 1440 + 200),
  via: "direct",
  agentVersion: "0.4.1",
  baseline: inOrder,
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
  securityUpdates: false,
  baseline: inOrder,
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
const web4 = server("01mabt5jjjev4rjy9xrjq2nbq7", "web-4", 2 * 1440, { ...web1, id: "srv_01mabt5jjjev4rjy9xrjq2nbq7", name: "web-4", securityUpdates: false, baseline: dockerFailed });
const joinedTo = (...peers: [Server, PeerState][]): Network => ({ peers: peers.map(([s, state]) => ({ serverId: s.id, state, since: ago(40) })) });
const servers = [web1, web4, db1, web2, web3, edge1, failed];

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

const updated = (name: string, installed: string | undefined, available: string, security = false) => ({ name, installed, available, security });
const upkeep: Upkeep = {
  rebootNeeded: true,
  rebootPackages: ["linux-image-6.8.0-88-generic", "libc6"],
  updates: {
    checkedAt: ago(130),
    packages: [
      updated("base-files", "13ubuntu10.2", "13ubuntu10.3"),
      updated("containerd.io", "2.1.4-1", "2.2.0-1"),
      updated("curl", "8.5.0-2ubuntu10.6", "8.5.0-2ubuntu10.7", true),
      updated("docker-ce", "5:28.5.1-1~ubuntu.24.04~noble", "5:29.0.2-1~ubuntu.24.04~noble"),
      updated("libssl3t64", "3.0.13-0ubuntu3.5", "3.0.13-0ubuntu3.7", true),
      updated("linux-image-6.8.0-90-generic", undefined, "6.8.0-90.91"),
      updated("openssh-server", "1:9.6p1-3ubuntu13.13", "1:9.6p1-3ubuntu13.14", true),
      updated("openssl", "3.0.13-0ubuntu3.5", "3.0.13-0ubuntu3.7", true),
      updated("python3-urllib3", "2.0.7-1ubuntu0.2", "2.0.7-1ubuntu0.3", true),
      updated("snapd", "2.71", "2.72"),
      updated("systemd", "255.4-1ubuntu8.10", "255.4-1ubuntu8.11"),
      updated("tzdata", "2025b-0ubuntu0.24.04.1", "2026c-0ubuntu0.24.04"),
    ],
  },
  sshLogins: [
    {
      user: "root",
      password: false,
      keys: [
        { type: "ssh-ed25519", fingerprint: "SHA256:9Qe1sVx0bT7kq2mWc4LhZr8yN5uJdFpA3iRoGgE6XtM", oneCommand: false, deploykit: true },
        { type: "ssh-ed25519", fingerprint: "SHA256:mB4zT1yVq8Kc6WnXj2RfHs9pLd0GuEo7AaIi5kNtJxY", comment: "marta@macbook", oneCommand: false, deploykit: false },
      ],
    },
    {
      user: "deploykit",
      password: false,
      keys: [{ type: "ssh-ed25519", fingerprint: "SHA256:Tz7uYh2QeXb5vLkRj0Wn8MsCc4PfGdA1oIi9EgU3aKt", oneCommand: true, deploykit: true }],
    },
  ],
  ports: [
    { port: 22, process: "sshd" },
    { port: 80, process: "docker-proxy" },
    { port: 443, process: "docker-proxy" },
  ],
};
const quietUpkeep: Upkeep = { ...upkeep, rebootNeeded: false, rebootPackages: [], updates: { ...upkeep.updates!, packages: [] } };
const oldLists: Upkeep = { ...quietUpkeep, updates: { ...quietUpkeep.updates!, checkedAt: ago(40 * 1440) } };
const exposedUpkeep: Upkeep = {
  ...upkeep,
  rebootNeeded: false,
  rebootPackages: [],
  sshLogins: [
    {
      user: "ubuntu",
      password: true,
      keys: [{ type: "ssh-rsa", fingerprint: "SHA256:Jw3bNn6TtRr9XxVv1LlPp4HhFfDdBb8ZzYyGg2CcMmK", oneCommand: false, deploykit: false }],
    },
  ],
  ports: [...upkeep.ports!, { port: 5432, process: "postgres" }, { port: 8722, address: "10.0.0.4", process: "deploykit-agent" }],
};
const unreadUpkeep: Upkeep = { ...upkeep, rebootNeeded: false, rebootPackages: [], updates: null, sshLogins: null, ports: null };
const run = (state: UpdatesRun["job"]["state"], began: number, ended: number | undefined, output: string): UpdatesRun => ({
  job: { id: "job_01mabt5jjjev4rjy9xrjq2nbq1", serverId: web1.id, kind: "updates", state, outputOmitted: 0, createdAt: ago(began), endedAt: ended === undefined ? undefined : ago(ended) },
  output,
});
const aptOutput = `Hit:1 http://archive.ubuntu.com/ubuntu noble InRelease
Get:2 http://security.ubuntu.com/ubuntu noble-security InRelease [126 kB]
Fetched 126 kB in 1s (118 kB/s)
Reading package lists...
Building dependency tree...
The following NEW packages will be installed:
  linux-image-6.8.0-90-generic
The following packages will be upgraded:
  base-files containerd.io curl docker-ce libssl3t64 openssh-server openssl
  python3-urllib3 snapd systemd tzdata
11 upgraded, 1 newly installed, 0 to remove and 0 not upgraded.
Preparing to unpack .../base-files_13ubuntu10.3_amd64.deb ...
Unpacking base-files (13ubuntu10.3) over (13ubuntu10.2) ...
Setting up base-files (13ubuntu10.3) ...
Setting up libssl3t64:amd64 (3.0.13-0ubuntu3.7) ...
`;
const aptFailure = `Err:3 https://download.docker.com/linux/ubuntu noble InRelease
  Could not resolve 'download.docker.com'
W: Failed to fetch https://download.docker.com/linux/ubuntu/dists/noble/InRelease  Could not resolve 'download.docker.com'
E: Unable to fetch some archives, maybe run apt-get update or try with --fix-missing?
apt-get upgrade: exit status 100
`;

const aptOneRepositoryGone = `Hit:1 http://archive.ubuntu.com/ubuntu noble InRelease
Err:2 https://ppa.example.com noble Release
  404  Not Found
E: The repository 'https://ppa.example.com noble Release' does not have a Release file.
Reading package lists...
12 upgraded, 0 newly installed, 0 to remove and 0 not upgraded.
`;

const appsOn = (s: Server) => ({
  apps: [
    drawnApp("Uptime Kuma", "uptime-kuma", s.id, 3001, 30 * 1440, {}),
    drawnApp("Site statistics", "plausible", s.id, 8000, 11 * 1440, { phase: "degraded", problem: { code: "unhealthy", message: "plausible is running, but its health check fails." } }),
    drawnApp("Umami", "umami", s.id, 3003, 1, { phase: "pulling", containers: [] }),
  ],
  templates: [],
});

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
  const page = (props: Partial<Parameters<typeof ServerView>[0]>) => shell(<ServerView organizationId={org} role="owner" connection={hetzner} providers={providers} release={release} servers={servers} apps={props.server && appsOn(props.server)} {...props} />);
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
    "server-ready-docker-failed": { page: page({ server: web4, agent: { info: { ...info, docker: undefined } }, usage, upkeep: { report: quietUpkeep } }) },
    "server-upkeep-docker-failed": { page: page({ place: "upkeep", server: web4, upkeep: { report: quietUpkeep } }) },
    "server-upkeep-setting-up": { page: page({ place: "upkeep", server: { ...web1, baseline: settingUp }, upkeep: { report: quietUpkeep } }) },
    "server-upkeep-without-apt": { page: page({ place: "upkeep", server: { ...web1, baseline: withoutApt }, upkeep: { report: { ...quietUpkeep, updates: null } } }) },
    "server-upkeep-turning-off": { page: page({ place: "upkeep", server: { ...web1, securityUpdates: false }, upkeep: { report: quietUpkeep } }) },
    "server-upkeep-before-baseline": { page: page({ place: "upkeep", server: { ...web1, baseline: [] }, upkeep: { report: upkeep } }) },
    "server-joined": {
      page: page({ server: { ...edge1, status: "ready", connected: true, via: "direct", agentVersion: "0.5.0", connectedAt: ago(0.2), baseline: settingUp }, connection: undefined, joined: true, apps: { apps: [], templates: [] } }),
    },
    "server-ready": { page: page({ server: web1, agent: { info }, usage, upkeep: { report: upkeep } }) },
    "server-network": { page: page({ server: { ...web1, networkAddress: "10.93.0.1", network: joinedTo([web4, "connected"], [db1, "unreachable"], [web2, "connecting"]) }, agent: { info }, usage, upkeep: { report: quietUpkeep } }) },
    "server-network-failed": {
      page: page({
        server: {
          ...web1,
          networkAddress: "10.93.0.1",
          network: {
            ...joinedTo([web4, "unreachable"], [db1, "unreachable"]),
            problem: { code: "port_taken", message: "Another program on the server uses UDP port 51830, which the private network needs." },
            output: "address already in use",
          },
        },
        agent: { info },
        usage,
        upkeep: { report: quietUpkeep },
      }),
    },
    "server-ready-member": { page: page({ server: web1, agent: { info }, role: "member", usage, upkeep: { report: quietUpkeep } }) },
    "server-exposed": { page: page({ server: web1, agent: { info }, usage, upkeep: { report: exposedUpkeep } }) },
    "server-rebooting": { page: page({ server: { ...web1, connected: false }, rebooting: true, usage: stoppedUsage }) },
    "server-upkeep": { page: page({ place: "upkeep", server: web1, upkeep: { report: upkeep, run: run("succeeded", 9 * 1440, 9 * 1440 - 2, aptOutput) } }) },
    "server-upkeep-quiet": { page: page({ place: "upkeep", server: web1, upkeep: { report: quietUpkeep, run: run("succeeded", 12, 10, aptOutput) } }) },
    "server-old-lists": { page: page({ server: web1, agent: { info }, usage, upkeep: { report: { ...oldLists, sshLogins: null } } }) },
    "server-upkeep-old-lists": { page: page({ place: "upkeep", server: web1, upkeep: { report: oldLists } }) },
    "server-upkeep-warned": { page: page({ place: "upkeep", server: web1, upkeep: { report: quietUpkeep, run: run("succeeded", 12, 10, aptOneRepositoryGone) } }) },
    "server-update-old-lists": { page: page({ place: "upkeep", server: web1, upkeep: { report: oldLists }, confirming: { server: web1, action: "update" } }) },
    "server-upkeep-exposed": { page: page({ place: "upkeep", server: web1, upkeep: { report: exposedUpkeep } }) },
    "server-upkeep-member": { page: page({ place: "upkeep", server: web1, role: "member", upkeep: { report: upkeep } }) },
    "server-upkeep-installing": { page: page({ place: "upkeep", server: web1, upkeep: { report: upkeep, run: run("running", 0.8, undefined, aptOutput) } }) },
    "server-upkeep-failed": { page: page({ place: "upkeep", server: web1, upkeep: { report: upkeep, run: run("failed", 5, 4, aptFailure) } }) },
    "server-upkeep-unread": { page: page({ place: "upkeep", server: web1, upkeep: { report: unreadUpkeep } }) },
    "server-upkeep-loading": { page: page({ place: "upkeep", server: web1 }) },
    "server-upkeep-old-agent": {
      page: page({ place: "upkeep", server: { ...web1, baseline: [] }, upkeep: { error: new ApiError(409, "The server's agent is too old to do this. Upgrade it first.") } }),
    },
    "server-upkeep-disconnected": { page: page({ place: "upkeep", server: db1, connection: undefined }) },
    "server-update": { page: page({ place: "upkeep", server: web1, upkeep: { report: upkeep }, confirming: { server: web1, action: "update" } }) },
    "server-reboot": { page: page({ place: "upkeep", server: web1, upkeep: { report: upkeep }, confirming: { server: web1, action: "reboot" } }) },
    "server-agent": { page: page({ place: "agent", server: web1, agent: { info } }) },
    "server-agent-disconnected": { page: page({ place: "agent", server: db1, connection: undefined }) },
    "server-disconnected": { page: page({ server: db1, connection: undefined, usage: stoppedUsage }) },
    "server-usage-loading": { page: page({ server: web1, agent: { info } }) },
    "server-apps-loading": { page: page({ server: web1, agent: { info }, usage, apps: {} }) },
    "server-apps-error": { page: page({ server: web1, agent: { info }, usage, apps: { error: unreachable } }) },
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
