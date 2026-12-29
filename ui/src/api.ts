import { t, type Params } from "./lang/index.ts";

export type User = {
  id: string;
  name: string;
  email: string;
  avatarUrl: string; // where to fetch their picture, a 256px square; "" for none
  createdAt: string;
  updatedAt: string;
};

export type SignupState = {
  open: boolean;
  firstUser: boolean;
};

export type Session = {
  id: string;
  userId: string;
  user?: User;
  client: string; // where it was started: an IPv4 address or an IPv6 /64; "" if not known
  userAgent: string; // the browser's User-Agent at log-in; "" if not known
  createdAt: string;
  activeAt: string; // when it was last used, to within 5 minutes
  expiresAt: string;
  confirmedAt?: string; // when its user last proved it was them, by logging in or confirming
};

/** SessionList is the user's sessions, most recently active first. */
export type SessionList = { sessions: Session[]; n: number };

export type AccessToken = {
  id: string;
  userId: string;
  name: string;
  hint: string;
  createdAt: string;
  usedAt?: string;
  expiresAt?: string;
};

export type AccessTokenList = { tokens: AccessToken[]; n: number };

export type NewAccessToken = { name: string; expiresAt?: string };

export type CreatedAccessToken = { token: AccessToken; secret: string };

export type DeviceLogin = {
  id: string;
  name: string;
  client: string;
  createdAt: string;
  expiresAt: string;
};

export type Role = "owner" | "admin" | "member";

export type Organization = {
  id: string;
  name: string;
  type: "personal" | "shared";
  personalUserId?: string;
  createdAt: string;
  updatedAt: string;
};

export type OrganizationList = { organizations: Organization[]; n: number };

export type MemberOrganization = Organization & { role: Role };

export type Member = {
  id: string;
  organizationId: string;
  userId: string;
  role: Role;
  user: User;
  createdAt: string;
  updatedAt: string;
};

export type MemberList = { members: Member[]; n: number };

export type Capability = "servers";

export type CredentialField = {
  key: string; // in a connection's credentials, and as "credentials.<key>" in field errors
  secret: boolean; // masked as it is typed, such as a token
};

/** Provider is a kind of account this install can connect to. */
export type Provider = {
  name: string; // the key connections refer to it by: "hetzner"
  title: string; // its own name, as it writes it: "Hetzner"
  capabilities: Capability[];
  fields: CredentialField[]; // in the order a form asks for them; none when it needs no credentials
};

export type ProviderList = { providers: Provider[] };

/** Connection is an organization's account at a provider. Its credentials never come back. */
export type Connection = {
  id: string;
  organizationId: string;
  provider: string;
  name: string;
  createdAt: string;
  updatedAt: string;
};

/** ConnectionList is oldest first. */
export type ConnectionList = { connections: Connection[]; n: number };

export type Credentials = Record<string, string>;

export type Region = { id: string; name: string; country?: string };

export type SizeRegion = {
  region: string;
  monthlyPrice?: string; // a decimal in ServerOptions.currency, before tax; absent when free
  soldOut?: boolean;
};

export type Size = {
  id: string;
  arch: string; // "amd64" or "arm64"
  cpus: number;
  memoryMb: number;
  diskGb: number;
  regions: SizeRegion[]; // the only regions it is made in, sold out or not
};

export type ServerOptions = {
  regions: Region[];
  sizes: Size[];
  currency?: string; // ISO 4217; absent when the provider charges nothing
};

export type ServerStatus = "creating" | "starting" | "running" | "ready" | "failed" | "deleting";

export type Problem = { code: ErrorCode; message: string; params?: Params };

export type Carrier = "direct" | "ssh" | "listen";

export type CarrierStatus = { carrier: Carrier; available: boolean; problem?: Problem };

export type BaselineItem = "docker" | "security_updates" | "time_sync";

export type BaselineState = "ok" | "fixing" | "waiting" | "failed" | "not_needed" | "unsupported";

export type BaselineReport = {
  item: BaselineItem;
  want: "on" | "off";
  state: BaselineState;
  since: string;
  problem?: { code: string; message: string };
  output?: string;
  nextAttemptAt?: string;
};

export type PeerState = "connecting" | "connected" | "unreachable";

export type Network = {
  problem?: { code: string; message: string; params?: Params };
  output?: string;
  peers: { serverId: string; state: PeerState; since: string }[];
};

export type Server = {
  id: string;
  organizationId: string;
  connectionId?: string;
  name: string;
  region?: string;
  size?: string;
  status: ServerStatus;
  cloudId?: string;
  ipv4?: string;
  ipv6?: string;
  sshPort?: number;
  listenPort?: number;
  connected: boolean;
  connectedAt?: string;
  via?: Carrier;
  agentVersion?: string;
  failedAgentVersion?: string;
  carriers?: CarrierStatus[];
  joinExpiresAt?: string;
  securityUpdates: boolean;
  baseline?: BaselineReport[];
  networkAddress?: string;
  network?: Network;
  problem?: Problem; // why it failed, only while failed
  attempts: number; // tries at the current status that failed and will be retried
  nextAttemptAt?: string;
  createdAt: string;
  updatedAt: string;
};

/** ServerList is oldest first. */
export type ServerList = { servers: Server[]; n: number };

export type NewServer = { connectionId: string; name: string; region: string; size: string; securityUpdates: boolean };

export type NewBroughtServer = { name: string; address?: string; sshPort?: number; listenPort?: number; securityUpdates: boolean };

export type AgentInstall = {
  join: string;
  args: string[];
  cloudInit: string;
  oneLiner?: string;
  offlineOneLiner: string;
};

export type InstallingServer = Server & { install: AgentInstall };

export type AgentInfo = {
  hostname: string;
  os: string;
  kernel: string;
  arch: string;
  agentVersion: string;
  protocol: number;
  docker?: string;
  carriers: CarrierStatus[];
};

export type ServerMetrics = {
  time: string;
  samples: number;
  cores: number;
  cpu: number;
  cpuPeak: number;
  memoryUsed: number;
  memoryPeak: number;
  memoryTotal: number;
  diskUsed: number;
  diskTotal: number;
  networkInPerSecond: number;
  networkInPerSecondPeak: number;
  networkOutPerSecond: number;
  networkOutPerSecondPeak: number;
};

export type ServerMetricList = { stepSeconds: number; clockOffsetSeconds?: number; metrics: ServerMetrics[] };

export type PackageUpgrade = { name: string; installed?: string; available: string; security: boolean };

export type SSHKey = { type: string; fingerprint: string; comment?: string; oneCommand: boolean; deploykit: boolean };

export type SSHLogin = { user: string; password: boolean; keys: SSHKey[] };

export type OpenPort = { port: number; address?: string; process?: string };

export type Upkeep = {
  rebootNeeded: boolean;
  rebootPackages: string[];
  updates: { checkedAt?: string; packages: PackageUpgrade[] } | null;
  sshLogins: SSHLogin[] | null;
  ports: OpenPort[] | null;
};

export type JobState = "running" | "succeeded" | "failed" | "cancelled" | "lost";

export type Job = {
  id: string;
  serverId: string;
  kind?: "updates";
  state: JobState;
  exitCode?: number;
  outputOmitted: number;
  createdAt: string;
  endedAt?: string;
};

export type JobList = { jobs: Job[]; n: number };

export type JobWithOutput = Job & { output: string; nextOffset: number };

export type AgentRelease = { url: string; version: string };

export type DatabaseEngine = "postgres" | "mysql" | "mariadb";

export type ServiceKind = DatabaseEngine | "mongodb" | "clickhouse" | "redis";

export type TemplateDomain = { name: string; service: string; port: number; about?: string };

export type Protocol = "tcp" | "udp";

export type TemplatePort = { name: string; service: string; port: number; protocol: Protocol; prefer?: number; fixed?: boolean; about?: string };

export type TemplateNeed = { name: string; engine: DatabaseEngine; version: string; about?: string };

export type TemplateQuestion = {
  label: string;
  hint?: string;
  group?: string;
  type: "text" | "email" | "password" | "number";
  options?: { value: string; label: string }[];
  default?: string;
  optional?: boolean;
  once?: boolean;
};

export type TemplateVariable = { name: string; from?: string; generate?: { kind: string }; ask?: TemplateQuestion };

export type TemplateService = {
  name: string;
  about?: string;
  kind?: ServiceKind;
  image: string;
  mounts?: { volume?: string; file?: string; path: string }[];
  runOnce?: boolean;
};

export type TemplateSummary = {
  slug: string;
  name: string;
  tagline: string;
  category: string;
  version: string;
  license: string;
  logoUrl: string;
  logoDarkUrl?: string;
  recommendedMemory: number;
  domains?: TemplateDomain[];
  needs?: TemplateNeed[];
  services: Pick<TemplateService, "name" | "about" | "kind" | "image" | "runOnce">[];
};

export type Template = Omit<TemplateSummary, "services"> & {
  categoryTitle: string;
  links: { website?: string; docs?: string; source: string };
  readme: string;
  ports?: TemplatePort[];
  variables?: TemplateVariable[];
  services: TemplateService[];
  next?: { title: string; text?: string }[];
};

export type TemplateCategory = { id: string; title: string };

export type Catalog = { categories: TemplateCategory[]; templates: TemplateSummary[] };

export type AppDomain = { name: string; host: string; hostPort?: number };

export type AppPort = { name: string; protocol: Protocol; hostPort: number };

export type AppPhase = "pulling" | "starting" | "running" | "degraded" | "failed" | "stopped" | "removing" | "removed";

export type AppProblemCode =
  | "image_not_found"
  | "image_denied"
  | "pull_failed"
  | "port_taken"
  | "no_network_left"
  | "disk_full"
  | "out_of_memory"
  | "exited"
  | "unhealthy"
  | "timed_out"
  | "refused"
  | "container_gone"
  | "no_engine"
  | "no_record";

export type AppProblem = { code: AppProblemCode; message: string; params?: Params; container?: string; output?: string };

export type ContainerStatus = "waiting" | "created" | "starting" | "running" | "healthy" | "unhealthy" | "restarting" | "exited";

export type ContainerState = {
  name: string;
  runOnce?: boolean;
  status: ContainerStatus;
  ready: boolean;
  exitCode?: number;
  restarts?: number;
  startedAt?: string;
};

export type AppState = {
  deploymentId?: string;
  phase: AppPhase;
  problem?: AppProblem;
  containers: ContainerState[];
  wentBackTo?: ContainerState[];
};

export type App = {
  id: string;
  organizationId: string;
  serverId: string;
  name: string;
  template: string;
  domains: AppDomain[];
  ports: AppPort[];
  want: "running" | "stopped" | "removed";
  deleteVolumes?: boolean;
  deploymentId: string;
  state?: AppState;
  sendProblem?: Problem;
  createdAt: string;
  updatedAt: string;
};

export type AppList = { apps: App[]; n: number };

export type AppInstall = {
  serverId: string;
  template: string;
  name: string;
  domains: AppDomain[];
  ports: AppPort[];
  answers: Record<string, string>;
};

export type DeploymentStatus = "in_progress" | "succeeded" | "failed" | "superseded";

export type Deployment = {
  id: string;
  appId: string;
  version: string;
  domains: AppDomain[];
  ports: AppPort[];
  rollbackTo?: string;
  createdBy?: string;
  status: DeploymentStatus;
  problem?: AppProblem;
  hasPlan: boolean;
  createdAt: string;
  endedAt?: string;
};

export type DeploymentList = { deployments: Deployment[]; n: number };

export type AppStep = { title: string; text?: string; open?: string; show?: { name: string; value: string }[] };

export type AppLogLine = { time: string; container: string; stderr?: boolean; text: string };

export type AppLogs = { lines: AppLogLine[] };

export type AppSettings = { template: { domains: TemplateDomain[]; ports: TemplatePort[] } };

export type ErrorCode =
  | "conflict"
  | "forbidden"
  | "internal"
  | "invalid"
  | "not_found"
  | "not_implemented"
  | "too_many_requests"
  | "unauthorized"
  | "unconfirmed";

export type FieldErrorCode = "invalid" | "required" | "taken" | "too_long" | "too_short";

export type FieldError = { code: FieldErrorCode; message: string; params?: Params };

export class ApiError extends Error {
  status: number; // 0 when the API wasn't reached
  code: ErrorCode | ""; // "" when the API didn't say
  params: Params;
  fields: Record<string, FieldError[]>; // by the field's key in the request's JSON, in the order found

  constructor(status: number, message: string, detail: { code?: ErrorCode; params?: Params; fields?: Record<string, FieldError[]> } = {}) {
    super(message);
    this.status = status;
    this.code = detail.code ?? "";
    this.params = detail.params ?? {};
    this.fields = detail.fields ?? {};
  }
}

/**
 * formErrors splits error for a form that shows the fields in keys: the first
 * message of each shown field, to put under it, and an alert for above the
 * form with the rest. That is the error itself when it has no field errors,
 * one made of the messages of the fields the form doesn't show, or null
 * when every field error has a place.
 */
export function formErrors<K extends string>(
  error: ApiError | null | undefined,
  keys: readonly K[],
): { fields: Partial<Record<K, string>>; alert: ApiError | null } {
  const fields: Partial<Record<K, string>> = {};
  if (!error) return { fields, alert: null };
  const rest = new Set<string>();
  let any = false;
  for (const [key, errors] of Object.entries(error.fields)) {
    if (errors.length === 0) continue;
    any = true;
    if ((keys as readonly string[]).includes(key)) {
      fields[key as K] = errors[0].message;
    } else {
      errors.forEach((e) => rest.add(e.message));
    }
  }
  if (!any) return { fields, alert: error };
  if (rest.size === 0) return { fields, alert: null };
  return { fields, alert: new ApiError(error.status, [...rest].join(" "), { code: error.code || undefined }) };
}

let confirmer: (() => Promise<boolean>) | null = null;
let confirming: Promise<boolean> | null = null;

export function setConfirmer(ask: () => Promise<boolean>): () => void {
  confirmer = ask;
  return () => {
    if (confirmer === ask) confirmer = null;
  };
}

function confirm(): Promise<boolean> {
  if (!confirmer) return Promise.resolve(false);
  confirming ??= confirmer().finally(() => {
    confirming = null;
  });
  return confirming;
}

async function request<T>(method: string, path: string, body?: unknown, retry = true): Promise<T> {
  const json = body !== undefined && !(body instanceof Blob);
  let res: Response;
  try {
    res = await fetch(`/api${path}`, {
      method,
      credentials: "same-origin",
      // A Blob, such as a picture, goes as its bytes, and fetch sends its type.
      headers: json ? { "Content-Type": "application/json" } : undefined,
      body: json ? JSON.stringify(body) : (body as Blob | undefined),
    });
  } catch {
    throw new ApiError(0, t("Can't reach deploykit. Check your connection and try again."));
  }
  // Outside Vite, as under node --test, there is no import.meta.env.
  if (import.meta.env?.DEV) {
    reportDevBuild(res.headers.get("X-Deploykit-Dev-Build"));
  }
  let data: unknown;
  try {
    const text = await res.text();
    if (!text && res.ok) return undefined as T;
    data = JSON.parse(text);
  } catch {
    throw new ApiError(res.status, t("deploykit sent an unreadable response ({status}).", { status: res.status }));
  }
  if (!res.ok) {
    const error = refusal(res.status, data);
    if (error.code === "unconfirmed" && retry && (await confirm())) {
      return request<T>(method, path, body, false);
    }
    throw error;
  }
  return data as T;
}

export function toApiError(err: unknown): ApiError {
  return err instanceof ApiError ? err : new ApiError(0, t("Something went wrong. Try again."));
}

export function refusal(status: number, data: unknown): ApiError {
  const error = isObject(data) ? data.error : undefined;
  if (!isObject(error) || typeof error.message !== "string") {
    return new ApiError(status, t("Request failed ({status}).", { status }));
  }
  const fields: Record<string, FieldError[]> = {};
  if (isObject(error.fields)) {
    for (const [key, list] of Object.entries(error.fields)) {
      if (!Array.isArray(list)) continue;
      const errors = list.filter((e): e is FieldError => isObject(e) && typeof e.code === "string" && typeof e.message === "string");
      if (errors.length > 0) fields[key] = errors;
    }
  }
  return new ApiError(status, error.message, {
    code: typeof error.code === "string" ? (error.code as ErrorCode) : undefined,
    params: isObject(error.params) ? (error.params as Params) : undefined,
    fields,
  });
}

function isObject(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

export const api = {
  logIn: (email: string, password: string) => request<Session>("POST", "/session", { email, password }),
  session: () => request<Session>("GET", "/session"),
  logOut: () => request<void>("DELETE", "/session"),
  // An "invalid" error on password when it isn't theirs.
  confirm: (password: string) => request<Session>("POST", "/session/confirm", { password }),
  sessions: () => request<SessionList>("GET", "/sessions"),
  // Logs one device out; 404 when it is already gone.
  logOutSession: (id: string) => request<void>("DELETE", `/sessions/${encodeURIComponent(id)}`),
  logOutOtherSessions: () => request<void>("DELETE", "/sessions"),
  signUp: (name: string, email: string, password: string) => request<Session>("POST", "/users", { name, email, password }),
  signupState: () => request<SignupState>("GET", "/signup"),
  updateUser: (name: string) => request<User>("PATCH", "/user", { name }),
  changeEmail: (email: string) => request<User>("PUT", "/user/email", { email }),
  // Ends the user's other sessions and keeps this one.
  changePassword: (password: string) => request<void>("PUT", "/user/password", { password }),
  setAvatar: (picture: Blob) => request<User>("PUT", "/user/avatar", picture),
  removeAvatar: () => request<User>("DELETE", "/user/avatar"),
  accessTokens: () => request<AccessTokenList>("GET", "/tokens"),
  createAccessToken: (token: NewAccessToken) => request<CreatedAccessToken>("POST", "/tokens", token),
  findDeviceLogin: (code: string) => request<DeviceLogin>("POST", "/device-logins/lookup", { code }),
  approveDeviceLogin: (code: string) => request<void>("POST", "/device-logins/approve", { code }),
  refuseDeviceLogin: (code: string) => request<void>("POST", "/device-logins/refuse", { code }),
  deleteAccessToken: (id: string) => request<void>("DELETE", `/tokens/${encodeURIComponent(id)}`),
  organizations: () => request<OrganizationList>("GET", "/organizations"),
  createOrganization: (name: string) => request<MemberOrganization>("POST", "/organizations", { name }),
  organization: (id: string) => request<MemberOrganization>("GET", organizationPath(id)),
  updateOrganization: (id: string, name: string) => request<MemberOrganization>("PATCH", organizationPath(id), { name }),
  members: (organizationId: string) => request<MemberList>("GET", `${organizationPath(organizationId)}/members`),
  updateMember: (organizationId: string, id: string, role: Role) => request<Member>("PATCH", `${organizationPath(organizationId)}/members/${encodeURIComponent(id)}`, { role }),
  removeMember: (organizationId: string, id: string) => request<void>("DELETE", `${organizationPath(organizationId)}/members/${encodeURIComponent(id)}`),
  providers: () => request<ProviderList>("GET", "/providers"),
  connections: (organizationId: string) => request<ConnectionList>("GET", `${organizationPath(organizationId)}/connections`),
  // The API checks the credentials with the provider first; a refusal is an "invalid" error with no fields.
  createConnection: (organizationId: string, provider: string, name: string, credentials: Credentials) =>
    request<Connection>("POST", `${organizationPath(organizationId)}/connections`, { provider, name, credentials }),
  // New credentials must reach the account the connection's servers are in.
  updateConnection: (organizationId: string, id: string, update: { name?: string; credentials?: Credentials }) =>
    request<Connection>("PATCH", connectionPath(organizationId, id), update),
  // A "conflict" error while servers use it.
  deleteConnection: (organizationId: string, id: string) => request<void>("DELETE", connectionPath(organizationId, id)),
  // It asks the provider, so it can take a second or two.
  serverOptions: (organizationId: string, connectionId: string) => request<ServerOptions>("GET", `${connectionPath(organizationId, connectionId)}/server-options`),
  servers: (organizationId: string) => request<ServerList>("GET", `${organizationPath(organizationId)}/servers`),
  server: (organizationId: string, id: string) => request<Server>("GET", serverPath(organizationId, id)),
  createServer: (organizationId: string, server: NewServer) => request<Server>("POST", `${organizationPath(organizationId)}/servers`, server),
  bringServer: (organizationId: string, server: NewBroughtServer) => request<InstallingServer>("POST", `${organizationPath(organizationId)}/servers`, server),
  updateServer: (organizationId: string, id: string, update: { securityUpdates: boolean }) => request<Server>("PATCH", serverPath(organizationId, id), update),
  reissueJoin: (organizationId: string, id: string) => request<InstallingServer>("POST", `${serverPath(organizationId, id)}/join`),
  upgradeAgent: (organizationId: string, id: string) => request<void>("POST", `${serverPath(organizationId, id)}/upgrade`),
  agent: (organizationId: string, id: string) => request<AgentInfo>("GET", `${serverPath(organizationId, id)}/agent`),
  liveServerMetrics: (organizationId: string, id: string, after?: string) =>
    request<ServerMetricList>("GET", `${serverPath(organizationId, id)}/metrics${after ? `?after=${encodeURIComponent(after)}` : ""}`),
  serverMetricsSince: (organizationId: string, id: string, from: Date) =>
    request<ServerMetricList>("GET", `${serverPath(organizationId, id)}/metrics?from=${encodeURIComponent(from.toISOString())}`),
  serverUpkeep: (organizationId: string, id: string) => request<Upkeep>("GET", `${serverPath(organizationId, id)}/upkeep`),
  installUpdates: (organizationId: string, id: string) => request<Job>("POST", `${serverPath(organizationId, id)}/updates`),
  rebootServer: (organizationId: string, id: string) => request<void>("POST", `${serverPath(organizationId, id)}/reboot`),
  latestUpdatesJob: (organizationId: string, id: string) =>
    request<JobList>("GET", `${serverPath(organizationId, id)}/jobs?kind=updates&limit=1`).then(({ jobs }) => jobs.at(0)),
  job: (organizationId: string, id: string, offset: number) =>
    request<JobWithOutput>("GET", `${organizationPath(organizationId)}/jobs/${encodeURIComponent(id)}?offset=${offset}`),
  catalog: () => request<Catalog>("GET", "/catalog"),
  template: (slug: string) => request<Template>("GET", `/catalog/${encodeURIComponent(slug)}`),
  apps: (organizationId: string) => request<AppList>("GET", `${organizationPath(organizationId)}/apps`),
  app: (organizationId: string, id: string) => request<App>("GET", appPath(organizationId, id)),
  installApp: (organizationId: string, install: AppInstall) => request<App>("POST", `${organizationPath(organizationId)}/apps`, install),
  updateApp: (organizationId: string, id: string, update: { name?: string; want?: "running" | "stopped" }) => request<App>("PATCH", appPath(organizationId, id), update),
  removeApp: (organizationId: string, id: string, deleteData: boolean) => request<App>("DELETE", `${appPath(organizationId, id)}?deleteVolumes=${deleteData}`),
  forgetApp: (organizationId: string, id: string) => request<void>("POST", `${appPath(organizationId, id)}/forget`),
  appSettings: (organizationId: string, id: string) => request<AppSettings>("GET", `${appPath(organizationId, id)}/settings`),
  appFirstSteps: (organizationId: string, id: string) => request<{ steps: AppStep[] }>("GET", `${appPath(organizationId, id)}/first-steps`).then(({ steps }) => steps),
  appLogs: (organizationId: string, id: string, after?: string) =>
    request<AppLogs>("GET", `${appPath(organizationId, id)}/logs${after ? `?after=${encodeURIComponent(after)}` : ""}`),
  deployments: (organizationId: string, id: string) => request<DeploymentList>("GET", `${appPath(organizationId, id)}/deployments`).then(({ deployments }) => deployments),
  deployAgain: (organizationId: string, id: string, after: string, changed: Partial<Pick<AppInstall, "domains" | "ports">> = {}) =>
    request<Deployment>("POST", `${appPath(organizationId, id)}/deployments`, { after, ...changed }),
  agentRelease: () => request<AgentRelease>("GET", "/agent"),
  deleteServer: (organizationId: string, id: string) => request<Server>("DELETE", serverPath(organizationId, id)),
  // Only a failed server; a "conflict" error for any other. The provider isn't asked, so it may still bill for it.
  forgetServer: (organizationId: string, id: string) => request<void>("POST", `${serverPath(organizationId, id)}/forget`),
};

function organizationPath(id: string) {
  return `/organizations/${encodeURIComponent(id)}`;
}

function connectionPath(organizationId: string, id: string) {
  return `${organizationPath(organizationId)}/connections/${encodeURIComponent(id)}`;
}

function serverPath(organizationId: string, id: string) {
  return `${organizationPath(organizationId)}/servers/${encodeURIComponent(id)}`;
}

function appPath(organizationId: string, id: string) {
  return `${organizationPath(organizationId)}/apps/${encodeURIComponent(id)}`;
}

// In development, the dev loop marks API responses served while the
// latest Go code fails to build, so the app can say it is running old
// code.
const devBuildListeners = new Set<(failed: boolean) => void>();

function reportDevBuild(state: string | null) {
  const failed = state === "failed";
  devBuildListeners.forEach((listener) => listener(failed));
}

export function onDevBuild(listener: (failed: boolean) => void): () => void {
  devBuildListeners.add(listener);
  return () => devBuildListeners.delete(listener);
}
