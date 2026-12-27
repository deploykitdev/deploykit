import { useEffect, useState, type ReactNode } from "react";
import { Link as RouterLink, useNavigate, useParams } from "react-router";
import { api, ApiError, toApiError, type AgentInfo, type AgentInstall, type AgentRelease, type Connection, type Provider, type Role, type Server } from "../../api";
import { Alert } from "../../components/Alert";
import { BackLink } from "../../components/BackLink";
import { Button, buttonClass, IconButton } from "../../components/Button";
import { Card, CardHeader } from "../../components/Card";
import { EmptyState } from "../../components/EmptyState";
import { AddIcon, DownloadIcon, MoreIcon, RebootIcon, ServerIcon, TerminalIcon } from "../../components/icons";
import { CopyButton } from "../../components/CopyField";
import { KeyValueList, type KeyValue } from "../../components/KeyValueList";
import { LinkButton } from "../../components/Link";
import { Menu, MenuItem, MenuPopup, MenuSeparator, MenuTrigger } from "../../components/Menu";
import { PageHeader } from "../../components/PageHeader";
import type { ScopeLink } from "../../components/ScopeSwitcher";
import { SkeletonText } from "../../components/Skeleton";
import { StatusLabel, type StatusKind } from "../../components/StatusLabel";
import { Time } from "../../components/Time";
import { useToast } from "../../components/Toast";
import { formatDuration } from "../../format";
import { t } from "../../lang";
import { useOrganization } from "../organization/OrganizationLayout";
import { canChangeServers } from "../organization/roles";
import { useShellHeader } from "../Shell";
import { nextPoll } from "../apps/list";
import { usePolled } from "../apps/usePolled";
import { useTemplates } from "../apps/useTemplates";
import { providerTitle } from "../settings/providers";
import { brought, canUpgrade, carrierName, carrierRows, enrolled, offersInstall, upgradeFailed, type CarrierRow } from "./agent";
import { AgentInstallCard } from "./AgentInstall";
import { AppsCard, type ServerApps } from "./AppsCard";
import { NetworkCard } from "./NetworkCard";
import { knowsEveryPeer } from "./network";
import { forgetInstall, rememberedInstall, rememberInstall } from "./installs";
import { isSettingUp, reportOf } from "./baseline";
import { ServerDialogs, type Confirming } from "./ServerDialogs";
import { UpkeepCard, UpkeepTab } from "./UpkeepCards";
import { isRebooting, listsAreOld, rebootTimeoutMs, type Reboot } from "./upkeep";
import { UsageCard } from "./UsageCard";
import { clockIsOff } from "./usage";
import { useUpkeep, type UpkeepState } from "./useUpkeep";
import { STRIP_SECONDS, useUsage, type Usage } from "./useUsage";
import { inProgress, serverNote, serverStatus } from "./status";

const fastPollMs = 3000;
const slowPollMs = 15_000;

type Failure = { title: string; error: ApiError };

function agentLeftBetweenReads(err: unknown) {
  return err instanceof ApiError && err.code === "conflict";
}

function failureTitle(action: Confirming["action"], name: string) {
  switch (action) {
    case "reissue":
      return t("Couldn't reissue the join for {name}", { name });
    case "delete":
      return t("Couldn't delete {name}", { name });
    case "forget":
      return t("Couldn't remove {name}", { name });
    case "reboot":
      return t("Couldn't reboot {name}", { name });
    case "update":
      return t("Couldn't install updates on {name}", { name });
  }
}

export type AgentInfoState = { info?: AgentInfo; error?: ApiError };

const notLoaded: Usage = { period: "live", updating: false };

export type ServerPlace = "overview" | "upkeep" | "agent";

export type ServerViewProps = {
  place?: ServerPlace;
  organizationId: string;
  role: Role;
  serverId?: string;
  server?: Server;
  servers?: Pick<Server, "id" | "name">[];
  notFound?: boolean;
  loadError?: ApiError | null;
  onRetry?: () => void;
  connection?: Connection;
  providers?: Provider[];
  release?: AgentRelease;
  agent?: AgentInfoState;
  apps?: ServerApps;
  usage?: Usage;
  upkeep?: UpkeepState;
  rebooting?: boolean;
  install?: AgentInstall;
  joined?: boolean;
  now?: Date;
  failure?: Failure | null;
  confirming?: Confirming | null;
  busy?: boolean;
  upgrading?: boolean;
  onAsk?: (confirming: Confirming) => void;
  onConfirm?: () => void;
  onCancel?: () => void;
  onUpgrade?: () => void;
  onSecurityUpdates?: (on: boolean) => void;
};

export function ServerView({
  place = "overview",
  organizationId,
  role,
  server: s,
  serverId = s?.id,
  servers = [],
  notFound,
  loadError,
  onRetry,
  connection,
  providers,
  release,
  agent,
  apps = {},
  usage = notLoaded,
  upkeep = {},
  rebooting = false,
  install,
  joined,
  now = new Date(),
  failure,
  confirming,
  busy = false,
  upgrading = false,
  onAsk,
  onConfirm,
  onCancel,
  onUpgrade,
  onSecurityUpdates,
}: ServerViewProps) {
  const admin = canChangeServers(role);
  const list = `/${organizationId}/servers`;
  const linkTo = (server: Pick<Server, "id" | "name">): ScopeLink => ({ name: server.name, to: `${list}/${server.id}` });
  const base = `${list}/${serverId}`;
  useShellHeader(
    serverId && !notFound && !loadError
      ? {
          kind: "server",
          scope: s && linkTo(s),
          servers: (servers.length > 0 ? servers : s ? [s] : []).map(linkTo),
          tabs: [
            { label: t("Overview"), to: base },
            { label: t("Upkeep"), to: `${base}/upkeep` },
            { label: t("Agent"), to: `${base}/agent` },
          ],
          tabsLabel: t("Server"),
          current: place === "overview" ? base : `${base}/${place}`,
        }
      : null,
  );
  if (notFound || loadError || !s) {
    return (
      <>
        <PageHeader back={<BackLink to={list}>{t("Servers")}</BackLink>} title={notFound ? t("Server not found") : s ? s.name : <SkeletonText size="metric" width={160} />} documentTitle={[t("Server"), t("Servers")]} />
        <div className="mt-6 max-w-2xl">
          {notFound ? (
            <Card>
              <EmptyState
                icon={ServerIcon}
                title={t("Server not found")}
                actions={
                  <RouterLink to={list} className={buttonClass()}>
                    {t("Back to servers")}
                  </RouterLink>
                }
              >
                {t("It was deleted, or it belongs to another organization.")}
              </EmptyState>
            </Card>
          ) : loadError ? (
            <Alert
              status="error"
              title={t("Couldn't load the server")}
              action={
                <Button size="sm" onClick={onRetry}>
                  {t("Try again")}
                </Button>
              }
            >
              {loadError.message}
            </Alert>
          ) : null}
        </div>
      </>
    );
  }

  const own = brought(s);
  const status = rebooting ? { kind: "running" as const, label: t("Rebooting") } : serverStatus(s, now);
  const note = serverNote(s, now);
  const docker = reportOf(s, "docker")?.state;
  const timeSync = reportOf(s, "time_sync")?.state;
  const provider = connection ? providerTitle(providers, connection.provider) : undefined;
  const details = <DetailsCard server={s} agent={agent} release={release} provider={provider} connection={connection} />;
  const upgradable = admin && canUpgrade(s, release);
  const reissuable = admin && enrolled(s);
  const reissue = () => onAsk?.({ server: s, action: "reissue" });
  const updates = upkeep.report?.updates;
  const installable = updates && (updates.packages.length > 0 || listsAreOld(updates.checkedAt, now));
  const installing = upkeep.run?.job.state === "running";
  const reboot = () => onAsk?.({ server: s, action: "reboot" });
  const maintainable = admin && s.connected && !rebooting;
  return (
    <>
      <PageHeader
        mono
        title={s.name}
        documentTitle={place === "agent" ? [t("Agent"), s.name] : place === "upkeep" ? [t("Upkeep"), s.name] : [s.name, t("Servers")]}
        status={<StatusLabel kind={status.kind}>{status.label}</StatusLabel>}
        facts={[
          s.ipv4 && <span className="font-mono">{s.ipv4}</span>,
          own ? t("Your own server") : connection && accountName(connection, provider),
          s.region && <span className="font-mono">{s.region}</span>,
        ]}
        actions={
          <>
            {place === "overview" && enrolled(s) && (
              <>
                {admin && (
                  <RouterLink to={`${base}/terminal`} className={buttonClass()}>
                    <TerminalIcon aria-hidden />
                    {t("Terminal")}
                  </RouterLink>
                )}
                <RouterLink to={`/${organizationId}/catalog`} className={buttonClass({ variant: "primary" })}>
                  <AddIcon aria-hidden />
                  {t("New app")}
                </RouterLink>
              </>
            )}
            {place === "upkeep" && maintainable && !installing && (
              <Button onClick={reboot}>
                <RebootIcon aria-hidden />
                {t("Reboot server")}
              </Button>
            )}
            {place === "upkeep" && maintainable && (installing || installable) && (
              <Button variant="primary" onClick={() => onAsk?.({ server: s, action: "update" })} busy={installing} busyLabel={t("Installing updates")}>
                <DownloadIcon aria-hidden />
                {t("Install updates")}
              </Button>
            )}
            {place === "agent" && reissuable && <Button onClick={reissue}>{t("Reissue join")}</Button>}
            {place === "agent" && upgradable && (
              <Button variant="primary" onClick={onUpgrade} busy={upgrading} busyLabel={t("Upgrading agent")}>
                {t("Upgrade agent")}
              </Button>
            )}
            {admin && (
              <Menu>
                <MenuTrigger render={<IconButton icon={MoreIcon} label={t("Actions for {name}", { name: s.name })} variant="secondary" />} />
                <MenuPopup align="end">
                  {place === "overview" && upgradable && (
                    <MenuItem disabled={upgrading} reason={t("It is being upgraded.")} onClick={onUpgrade}>
                      {t("Upgrade agent")}
                    </MenuItem>
                  )}
                  {place === "overview" && reissuable && (
                    <>
                      <MenuItem disabled={!maintainable || installing} reason={rebootRefusal(s, { rebooting, installing })} onClick={reboot}>
                        {t("Reboot server")}
                      </MenuItem>
                      <MenuItem onClick={reissue}>{t("Reissue join")}</MenuItem>
                      <MenuSeparator />
                    </>
                  )}
                  {own ? (
                    <MenuItem destructive onClick={() => onAsk?.({ server: s, action: "delete" })}>
                      {t("Remove from deploykit")}
                    </MenuItem>
                  ) : (
                    <MenuItem destructive disabled={s.status === "deleting"} reason={t("It is being deleted.")} onClick={() => onAsk?.({ server: s, action: "delete" })}>
                      {t("Delete server")}
                    </MenuItem>
                  )}
                  {!own && s.status === "failed" && (
                    <MenuItem destructive onClick={() => onAsk?.({ server: s, action: "forget" })}>
                      {t("Remove from deploykit")}
                    </MenuItem>
                  )}
                </MenuPopup>
              </Menu>
            )}
          </>
        }
      />
      <div className="mt-6 flex flex-col gap-6">
        {failure && (
          <Alert status={failure.error.status === 429 ? "warning" : "error"} title={failure.title}>
            {failure.error.message}
          </Alert>
        )}
        {s.status === "failed" && note && (
          <Alert status="error" title={t("Failed")}>
            {note}
          </Alert>
        )}
        {rebooting && (
          <Alert status="info" title={t("Rebooting")}>
            {t("The agent connects again on its own once the server is back up.")}
          </Alert>
        )}
        {enrolled(s) && !s.connected && !rebooting && (
          <Alert status="warning" title={t("Disconnected")}>
            {note}
          </Alert>
        )}
        {release && s.failedAgentVersion === release.version && upgradeFailed(s) && (
          <Alert
            status="warning"
            title={t("The agent couldn't be upgraded")}
            action={
              place === "overview" &&
              upgradable && (
                <Button size="sm" onClick={onUpgrade} busy={upgrading} busyLabel={t("Upgrading agent")}>
                  {t("Upgrade agent")}
                </Button>
              )
            }
          >
            {t("Upgrading it to {version} failed, so deploykit isn't upgrading any more agents on its own.", { version: release.version })}
          </Alert>
        )}
        {usage.readings && usage.error && usage.retry && usage.retry.downFor >= STRIP_SECONDS && (
          <Alert status="warning" title={t("Live usage stopped")} action={<LinkButton onClick={usage.retry.retryNow}>{t("Retry now")}</LinkButton>}>
            {usage.error.message}
          </Alert>
        )}
        {place === "overview" && clockIsOff(usage.clockOffsetSeconds) && (
          <Alert status="warning" title={t("This server's clock is wrong")}>
            {usage.clockOffsetSeconds > 0
              ? t("It is {duration} ahead, so its usage history is kept under the wrong time.", { duration: formatDuration(usage.clockOffsetSeconds) })
              : t("It is {duration} behind, so its usage history is kept under the wrong time.", { duration: formatDuration(-usage.clockOffsetSeconds) })}{" "}
            {timeSync === "ok" && t("Time sync is on, so check that the server can reach a time server.")}
            {(!timeSync || timeSync === "unsupported") && t("Turn on time sync on the server.")}
          </Alert>
        )}
        {place === "overview" && joined && enrolled(s) && (
          <Alert status="success" title={t("The agent joined")}>
            {docker === "ok"
              ? t("deploykit can run apps on this server now.")
              : docker !== "failed" && t("deploykit is setting up Docker, then it can run apps on this server.")}
          </Alert>
        )}
        {place === "upkeep" ? (
          enrolled(s) ? (
            <UpkeepTab server={s} release={release} admin={admin} state={upkeep} now={now} onSecurityUpdates={onSecurityUpdates} />
          ) : (
            <Card>
              <EmptyState icon={ServerIcon} title={t("No agent yet")}>
                {t("Updates, SSH access and open ports show here once the agent joins.")}
              </EmptyState>
            </Card>
          )
        ) : place === "agent" ? (
          <Columns side={<AgentCard server={s} now={now} release={release} />}>
            <CarriersCard server={s} />
          </Columns>
        ) : enrolled(s) ? (
          <RunningServer
            key={s.id}
            usage={usage}
            now={now}
            apps={<AppsCard server={s} state={apps} now={now} />}
            upkeep={<UpkeepCard server={s} state={upkeep} now={now} to={`${base}/upkeep`} />}
            details={
              <>
                {details}
                <NetworkCard server={s} servers={servers} list={list} />
              </>
            }
          />
        ) : (
          <Columns side={details}>
            {offersInstall(s, now) && (
              <AgentInstallCard
                key={install?.join}
                server={s}
                install={install}
                now={now}
                admin={admin}
                reissuing={busy && confirming?.action === "reissue"}
                onReissue={reissue}
              />
            )}
            <AgentCard server={s} now={now} release={release} />
          </Columns>
        )}
      </div>
      <ServerDialogs confirming={confirming} providerOf={() => provider} agentUrl={release?.url} updates={updates?.packages} busy={busy} onConfirm={onConfirm} onCancel={onCancel} />
    </>
  );
}

function rebootRefusal(s: Server, { rebooting, installing }: { rebooting: boolean; installing: boolean }) {
  if (rebooting) return t("It is rebooting.");
  if (!s.connected) return t("Its agent isn't connected.");
  return installing ? t("Updates are being installed.") : undefined;
}

function accountName(connection: Connection, provider: string | undefined) {
  return connection.name === provider ? provider : t("{account}, {provider}", { account: connection.name, provider: provider ?? "" });
}

function Columns({ side, children }: { side: ReactNode; children: ReactNode }) {
  return (
    <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_400px]">
      <div className="flex min-w-0 flex-col gap-6">{children}</div>
      <div className="flex min-w-0 flex-col gap-6">{side}</div>
    </div>
  );
}

function RunningServer({ usage, now, apps, upkeep, details }: { usage: Usage; now: Date; apps: ReactNode; upkeep: ReactNode; details: ReactNode }) {
  return (
    <>
      <UsageCard usage={usage} now={now} />
      <Columns
        side={
          <>
            {upkeep}
            {details}
          </>
        }
      >
        {apps}
      </Columns>
    </>
  );
}

function AgentVersion({ server: s, release }: { server: Server; release?: AgentRelease }) {
  return (
    <span>
      <span className="font-mono">{s.agentVersion}</span>
      {canUpgrade(s, release) && release && <span className="text-muted"> · {t("{version} available", { version: release.version })}</span>}
    </span>
  );
}

function AgentCard({ server: s, now, release }: { server: Server; now: Date; release?: AgentRelease }) {
  const dash = <span className="text-subtle">—</span>;
  let connection: ReactNode;
  if (s.connected) {
    connection = (
      <span className="inline-flex items-center gap-1.5">
        <StatusLabel kind="healthy">{t("Connected")}</StatusLabel>
        {s.connectedAt && <Time date={new Date(s.connectedAt)} now={now} label={(time) => t("since {time}", { time })} className="text-muted" />}
      </span>
    );
  } else if (enrolled(s)) {
    connection = <StatusLabel kind="unreachable">{t("Disconnected")}</StatusLabel>;
  } else {
    connection = <span className="text-muted">{inProgress(s.status) || s.status === "failed" ? t("Not installed") : t("Not joined yet")}</span>;
  }
  return (
    <Card>
      <CardHeader title={t("Agent")} />
      <div className="px-5 py-3">
        <KeyValueList
          items={[
            { label: t("Status"), value: connection },
            { label: t("Carrier"), value: s.via ? (s.connected ? carrierName(s.via) : t("{carrier}, in its last session", { carrier: carrierName(s.via) })) : dash },
            { label: t("Version"), value: s.agentVersion ? <AgentVersion server={s} release={release} /> : dash },
          ]}
        />
      </div>
    </Card>
  );
}

function carrierText(row: CarrierRow): string {
  switch (row.carrier) {
    case "direct":
      return t("The agent connects to deploykit.");
    case "ssh":
      return row.port ? t("deploykit connects through the server's SSH daemon, on port {port}.", { port: row.port }) : t("deploykit connects through the server's SSH daemon.");
    case "listen":
      return row.port ? t("deploykit connects to the agent, on port {port}.", { port: row.port }) : t("deploykit connects to the agent's own port.");
  }
}

function carrierState(row: CarrierRow): { kind: StatusKind; label: string } {
  switch (row.state) {
    case "in-use":
      return { kind: "healthy", label: t("In use") };
    case "available":
      return { kind: "healthy", label: t("Available") };
    case "unavailable":
      return { kind: "warning", label: t("Unavailable") };
    case "off":
      return { kind: "stopped", label: t("carrier|Off") };
    case "unknown":
      return { kind: "queued", label: t("Not tried yet") };
  }
}

function CarriersCard({ server: s }: { server: Server }) {
  return (
    <Card>
      <CardHeader title={t("Carriers")} />
      <ul>
        {carrierRows(s).map((row) => {
          const state = carrierState(row);
          return (
            <li key={row.carrier} className="flex min-h-14 items-center gap-3 border-b border-line px-4 py-2.5 last:border-b-0 sm:px-5">
              <div className="min-w-0 flex-1">
                <p className="text-ui font-medium">{carrierName(row.carrier)}</p>
                <p className="mt-0.5 text-xs text-muted">{row.problem?.message ?? carrierText(row)}</p>
              </div>
              <StatusLabel kind={state.kind} className="shrink-0">
                {state.label}
              </StatusLabel>
            </li>
          );
        })}
      </ul>
    </Card>
  );
}

function CopyableAddress({ address, label }: { address: string; label: string }) {
  const toast = useToast();
  return (
    <span className="flex items-center gap-1">
      <span className="min-w-0 truncate font-mono">{address}</span>
      <CopyButton value={address} label={label} onFail={() => toast.add({ type: "error", title: t("Couldn't copy it"), description: t("Select the address and copy it yourself.") })} />
    </span>
  );
}

function machineRows(info: AgentInfo | undefined): KeyValue[] {
  const loading = <SkeletonText width={120} />;
  return [
    { label: t("Hostname"), value: info?.hostname ?? loading, mono: true },
    { label: t("System"), value: info ? t("{os}, {arch}", { os: info.os, arch: info.arch }) : loading },
    { label: t("Kernel"), value: info?.kernel ?? loading, mono: true },
    { label: t("Docker"), value: !info ? loading : info.docker ? <span className="font-mono">{info.docker}</span> : <span className="text-muted">{t("Not installed")}</span> },
  ];
}

function DetailsCard({
  server: s,
  agent,
  release,
  provider,
  connection,
}: {
  server: Server;
  agent?: AgentInfoState;
  release?: AgentRelease;
  provider?: string;
  connection?: Connection;
}) {
  const dash = <span className="text-subtle">—</span>;
  const machineProblem = agent?.error?.message ?? (enrolled(s) && !s.connected ? t("The system's details show while the agent is connected.") : undefined);
  return (
    <Card>
      <CardHeader title={t("Details")} />
      <div className="px-4 py-2.5 sm:px-5">
        <KeyValueList
          items={[
            { label: t("IPv4"), value: s.ipv4 ? <CopyableAddress address={s.ipv4} label={t("Copy IPv4 address")} /> : dash },
            { label: t("IPv6"), value: s.ipv6 ? <CopyableAddress address={s.ipv6} label={t("Copy IPv6 address")} /> : dash },
            ...(brought(s)
              ? []
              : [
                  { label: t("Account"), value: connection ? accountName(connection, provider) : dash },
                  { label: t("Location"), value: s.region ?? dash, mono: Boolean(s.region) },
                  { label: t("Size"), value: s.size ?? dash, mono: Boolean(s.size) },
                ]),
            ...(s.connected && !agent?.error ? machineRows(agent?.info) : []),
            ...(s.agentVersion ? [{ label: t("Agent"), value: <AgentVersion server={s} release={release} /> }] : []),
            { label: t("Added"), value: <Time date={new Date(s.createdAt)} /> },
          ]}
        />
        {machineProblem && <p className="py-1.5 text-ui text-muted">{machineProblem}</p>}
      </div>
    </Card>
  );
}

export function ServerPage({ place }: { place: ServerPlace }) {
  const { server: id = "" } = useParams();
  return <LoadedServer key={id} id={id} place={place} />;
}

function LoadedServer({ id, place }: { id: string; place: ServerPlace }) {
  const { organization } = useOrganization();
  const navigate = useNavigate();
  const toast = useToast();
  const [server, setServer] = useState<Server>();
  const [servers, setServers] = useState<Server[]>();
  const [notFound, setNotFound] = useState(false);
  const [connections, setConnections] = useState<Connection[]>();
  const [providers, setProviders] = useState<Provider[]>();
  const [release, setRelease] = useState<AgentRelease>();
  const [loadError, setLoadError] = useState<ApiError | null>(null);
  const [attempt, setAttempt] = useState(0);
  const [missed, setMissed] = useState(0);
  const [agent, setAgent] = useState<AgentInfoState>();
  const [install, setInstall] = useState(() => rememberedInstall(id));
  const [joined, setJoined] = useState(false);
  const [failure, setFailure] = useState<Failure | null>(null);
  const [confirming, setConfirming] = useState<Confirming | null>(null);
  const [busy, setBusy] = useState(false);
  const [upgrading, setUpgrading] = useState(false);
  const [reboot, setReboot] = useState<Reboot | null>(null);
  const rebooting = isRebooting(reboot, server, Date.now());

  function leaveOn401(err: unknown) {
    if (err instanceof ApiError && err.status === 401) {
      navigate("/login", { replace: true });
      return true;
    }
    return false;
  }

  useEffect(() => {
    let cancelled = false;
    Promise.all([api.server(organization.id, id), api.connections(organization.id), api.providers(), api.agentRelease().catch(() => undefined), api.servers(organization.id).catch(() => undefined)])
      .then(([s, conns, catalog, r, all]) => {
        if (cancelled) return;
        setServer(s);
        setConnections(conns.connections);
        setProviders(catalog.providers);
        setRelease(r);
        setServers(all?.servers);
      })
      .catch((err) => {
        if (cancelled || leaveOn401(err)) return;
        if (err instanceof ApiError && (err.status === 404 || err.status === 400)) {
          setNotFound(true);
          return;
        }
        setLoadError(toApiError(err));
      });
    return () => {
      cancelled = true;
    };
  }, [organization.id, id, attempt]);

  useEffect(() => {
    if (!server) return;
    const delay = inProgress(server.status) || server.status === "running" || rebooting || isSettingUp(server) ? fastPollMs : slowPollMs;
    let cancelled = false;
    const timer = setTimeout(() => {
      api
        .server(organization.id, id)
        .then((s) => !cancelled && setServer(s))
        .catch((err) => {
          if (cancelled || leaveOn401(err)) return;
          if (err instanceof ApiError && err.status === 404) {
            toast.add({ title: t("{name} was deleted", { name: server.name }) });
            navigate(`/${organization.id}/servers`, { replace: true });
            return;
          }
          setMissed((n) => n + 1);
        });
    }, delay);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [server, missed, rebooting, organization.id, id]);

  const newPeers = servers !== undefined && !knowsEveryPeer(server?.network, servers);
  useEffect(() => {
    if (!newPeers) return;
    let cancelled = false;
    api
      .servers(organization.id)
      .then((all) => !cancelled && setServers(all.servers))
      .catch(leaveOn401);
    return () => {
      cancelled = true;
    };
  }, [newPeers, organization.id]);

  useEffect(() => {
    if (!reboot || rebooting || !server) return;
    setReboot(null);
    if (Date.now() - reboot.askedAt <= rebootTimeoutMs) toast.add({ title: t("{name} is back up", { name: server.name }) });
  }, [reboot, rebooting, server]);

  const ready = server ? enrolled(server) : false;
  useEffect(() => {
    if (ready && install) {
      forgetInstall(id);
      setInstall(undefined);
      setJoined(true);
    }
  }, [ready, install, id]);

  const connected = server?.connected ?? false;
  const usage = useUsage(organization.id, id, { shown: ready && place === "overview", connected });
  const session = `${server?.connectedAt ?? ""}${server?.agentVersion ?? ""}`;
  const upkeep = useUpkeep(organization.id, id, { shown: ready && place !== "agent", connected, session });
  const templates = useTemplates();
  const apps = usePolled(
    ready && place === "overview" ? organization.id : null,
    () => api.apps(organization.id).then((list) => list.apps.filter((app) => app.serverId === id)),
    nextPoll,
  );
  useEffect(() => {
    if (!connected) {
      setAgent(undefined);
      return;
    }
    let cancelled = false;
    api
      .agent(organization.id, id)
      .then((info) => !cancelled && setAgent({ info }))
      .catch((err) => {
        if (cancelled || leaveOn401(err)) return;
        if (agentLeftBetweenReads(err)) return;
        setAgent({ error: toApiError(err) });
      });
    return () => {
      cancelled = true;
    };
  }, [connected, session, organization.id, id]);

  async function confirm() {
    if (!confirming || busy) return;
    const { server: s, action } = confirming;
    setBusy(true);
    setFailure(null);
    try {
      if (action === "reissue") {
        const { install: made, ...updated } = await api.reissueJoin(organization.id, s.id);
        rememberInstall(s.id, made);
        setInstall(made);
        setJoined(false);
        setServer(updated);
      } else if (action === "delete") {
        const updated = await api.deleteServer(organization.id, s.id);
        if (brought(s)) {
          forgetInstall(s.id);
          toast.add({ title: t("Removed {name} from deploykit", { name: s.name }) });
          navigate(`/${organization.id}/servers`);
        } else {
          setServer(updated);
          toast.add({ title: t("Deleting {name}", { name: s.name }) });
        }
      } else if (action === "reboot") {
        await api.rebootServer(organization.id, s.id);
        setReboot({ askedAt: Date.now(), session: s.connectedAt });
      } else if (action === "update") {
        upkeep.started(await api.installUpdates(organization.id, s.id));
      } else {
        await api.forgetServer(organization.id, s.id);
        toast.add({ title: t("Removed {name} from deploykit", { name: s.name }) });
        navigate(`/${organization.id}/servers`);
      }
      setConfirming(null);
    } catch (err) {
      if (leaveOn401(err)) return;
      setConfirming(null);
      setFailure({ title: failureTitle(action, s.name), error: toApiError(err) });
      if (action === "reboot" || action === "update") upkeep.refused();
    } finally {
      setBusy(false);
    }
  }

  async function upgrade() {
    if (!server || upgrading) return;
    setUpgrading(true);
    setFailure(null);
    try {
      await api.upgradeAgent(organization.id, server.id);
      toast.add({ title: t("Upgrading the agent on {name}", { name: server.name }), description: t("It reconnects on its own once it's done.") });
    } catch (err) {
      if (leaveOn401(err)) return;
      setFailure({ title: t("Couldn't upgrade the agent on {name}", { name: server.name }), error: toApiError(err) });
    } finally {
      setUpgrading(false);
    }
  }

  async function setSecurityUpdates(on: boolean) {
    if (!server) return;
    const before = server.securityUpdates;
    setServer({ ...server, securityUpdates: on });
    setFailure(null);
    try {
      setServer(await api.updateServer(organization.id, server.id, { securityUpdates: on }));
    } catch (err) {
      if (leaveOn401(err)) return;
      setServer((s) => s && { ...s, securityUpdates: before });
      setFailure({
        title: on ? t("Couldn't turn on security updates on {name}", { name: server.name }) : t("Couldn't turn off security updates on {name}", { name: server.name }),
        error: toApiError(err),
      });
    }
  }

  return (
    <ServerView
      place={place}
      organizationId={organization.id}
      role={organization.role}
      serverId={id}
      server={server}
      servers={servers}
      notFound={notFound}
      loadError={loadError}
      onRetry={() => {
        setLoadError(null);
        setAttempt((n) => n + 1);
      }}
      connection={connections?.find((c) => c.id === server?.connectionId)}
      providers={providers}
      release={release}
      agent={agent}
      apps={{ apps: apps.value, templates, error: apps.error, onRetry: apps.retry }}
      usage={usage}
      upkeep={upkeep.state}
      rebooting={rebooting}
      install={install}
      joined={joined}
      failure={failure}
      confirming={confirming}
      busy={busy}
      upgrading={upgrading}
      onAsk={(c) => {
        setFailure(null);
        setConfirming(c);
      }}
      onConfirm={confirm}
      onCancel={() => !busy && setConfirming(null)}
      onUpgrade={upgrade}
      onSecurityUpdates={setSecurityUpdates}
    />
  );
}
