import { useEffect, useState } from "react";
import { Link as RouterLink, useNavigate } from "react-router";
import { api, ApiError, toApiError, type AgentRelease, type Connection, type Provider, type Role, type Server } from "../../api";
import { Alert } from "../../components/Alert";
import { Button, buttonClass, IconButton } from "../../components/Button";
import { Card, CardFooter } from "../../components/Card";
import { CopyButton } from "../../components/CopyField";
import { cx } from "../../components/cx";
import { ActionCell, ActionHeader, Cell, DataTable, foldCell, foldTitle, HeaderCell, Row, RowTitle, TableBody, TableHead } from "../../components/DataTable";
import { EmptyState } from "../../components/EmptyState";
import { AddIcon, MoreIcon, ServerIcon } from "../../components/icons";
import { Menu, MenuItem, MenuPopup, MenuTrigger } from "../../components/Menu";
import { PageHeader } from "../../components/PageHeader";
import { SkeletonGroup, SkeletonText } from "../../components/Skeleton";
import { StatusLabel } from "../../components/StatusLabel";
import { useToast } from "../../components/Toast";
import { t } from "../../lang";
import { useOrganization } from "../organization/OrganizationLayout";
import { canChangeServers } from "../organization/roles";
import { settingsPath } from "../settings/sections";
import { providerTitle, serverMakers } from "../settings/providers";
import { brought, connectedOver, forgetting } from "./agent";
import { ServerDialogs, type Confirming } from "./ServerDialogs";
import { awaitingAgent, inProgress, serverNote, serverStatus } from "./status";

const pollMs = 3000;
const agentPollMs = 10_000;

const serverCell = cx(foldTitle, "sm:w-1/4 sm:max-w-0");

type Failure = { title: string; error: ApiError };

export type ServersViewProps = {
  organizationId: string;
  role: Role;
  /** Left out while they load. */
  servers?: Server[];
  connections?: Connection[];
  providers?: Provider[];
  agentUrl?: string;
  now?: Date;
  loadError?: ApiError | null;
  onRetry?: () => void;
  failure?: Failure | null;
  confirming?: Confirming | null;
  busy?: boolean;
  onAsk?: (confirming: Confirming) => void;
  onConfirm?: () => void;
  onCancel?: () => void;
};

export function ServersView({
  organizationId,
  role,
  servers,
  connections,
  providers,
  agentUrl,
  now = new Date(),
  loadError,
  onRetry,
  failure,
  confirming,
  busy = false,
  onAsk,
  onConfirm,
  onCancel,
}: ServersViewProps) {
  const admin = canChangeServers(role);
  const makers = serverMakers(connections, providers);
  const loaded = servers && connections && providers;
  const failed = servers?.filter((s) => s.status === "failed").length ?? 0;
  const newServer = `/${organizationId}/servers/new`;
  const providerOf = (server: Server) => {
    const connection = connections?.find((c) => c.id === server.connectionId);
    return connection ? providerTitle(providers, connection.provider) : undefined;
  };
  return (
    <>
      <PageHeader
        title={t("Servers")}
        facts={
          servers
            ? servers.length > 0
              ? [
                  t("{n, plural, one {# server} other {# servers}}", { n: servers.length }),
                  failed > 0 && <span className="text-fg">{t("{n} failed", { n: failed })}</span>,
                ]
              : undefined
            : loadError
              ? undefined
              : [<SkeletonText size="sm" width={72} />]
        }
        actions={
          admin &&
          servers &&
          servers.length > 0 && (
            <RouterLink to={newServer} className={buttonClass({ variant: "primary" })}>
              <AddIcon aria-hidden />
              {t("Add server")}
            </RouterLink>
          )
        }
      />
      <div className="mt-6 flex flex-col gap-6">
        {failure && (
          <Alert status={failure.error.status === 429 ? "warning" : "error"} title={failure.title}>
            {failure.error.message}
          </Alert>
        )}
        {loadError ? (
          <Alert
            status="error"
            title={t("Couldn't load the servers")}
            action={
              <Button size="sm" onClick={onRetry}>
                {t("Try again")}
              </Button>
            }
          >
            {loadError.message}
          </Alert>
        ) : !loaded ? (
          <Card>
            <SkeletonGroup label={t("Loading servers")}>
              <DataTable aria-hidden>
                <ServersHead />
                <TableBody>
                  {[40, 52, 32].map((w) => (
                    <Row key={w}>
                      <Cell className={serverCell}>
                        <SkeletonText size="sm" width={`${w}%`} />
                      </Cell>
                      {[64, 96, 40, 40, 72].map((cw, j) => (
                        <Cell key={j} className={foldCell}>
                          <SkeletonText width={cw} />
                        </Cell>
                      ))}
                      <Cell />
                    </Row>
                  ))}
                </TableBody>
              </DataTable>
            </SkeletonGroup>
          </Card>
        ) : servers.length === 0 ? (
          <Card>
            <NoServers admin={admin} canMake={makers.length > 0} organizationId={organizationId} newServer={newServer} />
          </Card>
        ) : (
          <Card>
            <DataTable>
              <ServersHead />
              <TableBody>
                {servers.map((s) => (
                  <ServerRow
                    key={s.id}
                    organizationId={organizationId}
                    server={s}
                    now={now}
                    connection={connections.find((c) => c.id === s.connectionId)}
                    providers={providers}
                    admin={admin}
                    onAsk={onAsk}
                  />
                ))}
              </TableBody>
            </DataTable>
            <CardFooter note={t("Showing {n, plural, one {# server} other {all # servers}}", { n: servers.length })} className="justify-start" />
          </Card>
        )}
      </div>
      <ServerDialogs confirming={confirming} providerOf={providerOf} agentUrl={agentUrl} busy={busy} onConfirm={onConfirm} onCancel={onCancel} />
    </>
  );
}

function NoServers({ admin, canMake, organizationId, newServer }: { admin: boolean; canMake: boolean; organizationId: string; newServer: string }) {
  return (
    <EmptyState
      icon={ServerIcon}
      title={t("No servers yet")}
      actions={
        admin && (
          <>
            {!canMake && (
              <RouterLink to={settingsPath(organizationId, "connections")} className={buttonClass({ size: "lg" })}>
                {t("Connect a provider")}
              </RouterLink>
            )}
            <RouterLink to={newServer} className={buttonClass({ variant: "primary", size: "lg" })}>
              <AddIcon aria-hidden />
              {t("Add server")}
            </RouterLink>
          </>
        )
      }
    >
      {!admin
        ? t("Owners and admins add the organization's servers.")
        : canMake
          ? t("Create one through a connection, in the region and size you choose, or bring a Linux server of your own.")
          : t("Bring a Linux server of your own, or connect the organization's account at a provider, such as Hetzner, to create them there.")}
    </EmptyState>
  );
}

function ServersHead() {
  return (
    <TableHead className={foldCell}>
      <HeaderCell>{t("Server")}</HeaderCell>
      <HeaderCell className={foldCell}>{t("Status")}</HeaderCell>
      <HeaderCell className={foldCell}>{t("IP address")}</HeaderCell>
      <HeaderCell className={foldCell}>{t("Region")}</HeaderCell>
      <HeaderCell className={foldCell}>{t("Size")}</HeaderCell>
      <HeaderCell className={foldCell}>{t("Connection")}</HeaderCell>
      <ActionHeader />
    </TableHead>
  );
}

function ServerRow({
  organizationId,
  server: s,
  now,
  connection,
  providers,
  admin,
  onAsk,
}: {
  organizationId: string;
  server: Server;
  now: Date;
  connection?: Connection;
  providers: Provider[];
  admin: boolean;
  onAsk?: (confirming: Confirming) => void;
}) {
  const status = serverStatus(s, now);
  const note = serverNote(s, now) ?? (s.status === "ready" && s.connected && s.via ? connectedOver(s.via) : undefined);
  const label = t("Actions for {name}", { name: s.name });
  const own = brought(s);
  const statusLabel = (size?: "sm") => (
    <StatusLabel kind={status.kind} size={size}>
      {status.label}
    </StatusLabel>
  );
  const dash = <span className="text-muted">—</span>;
  return (
    <Row>
      <Cell className={serverCell}>
        <RowTitle
          mono
          title={
            <RouterLink to={`/${organizationId}/servers/${s.id}`} className="rounded-sm underline-offset-2 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus">
              {s.name}
            </RouterLink>
          }
          folded={[statusLabel("sm"), note ?? (s.ipv4 && <span className="font-mono">{s.ipv4}</span>)]}
        />
      </Cell>
      <Cell className={foldCell}>
        {statusLabel()}
        {note && <p className="mt-0.5 max-w-72 text-xs text-muted">{note}</p>}
      </Cell>
      <Cell className={cx(foldCell, "whitespace-nowrap")}>
        {s.ipv4 ? (
          <span className="inline-flex items-center gap-1">
            <span className="font-mono">{s.ipv4}</span>
            <CopyButton value={s.ipv4} label={t("Copy IP address of {name}", { name: s.name })} />
          </span>
        ) : (
          dash
        )}
      </Cell>
      <Cell className={cx(foldCell, "font-mono")}>{s.region || dash}</Cell>
      <Cell className={cx(foldCell, "font-mono")}>{s.size || dash}</Cell>
      <Cell className={cx(foldCell, "max-w-48")}>
        {own ? (
          <span className="text-muted">{t("Your own server")}</span>
        ) : connection ? (
          <>
            <p className="truncate">{connection.name}</p>
            {connection.name !== providerTitle(providers, connection.provider) && (
              <p className="truncate text-xs text-muted">{providerTitle(providers, connection.provider)}</p>
            )}
          </>
        ) : (
          dash
        )}
      </Cell>
      <ActionCell label={label}>
        {admin && (
          <Menu>
            <MenuTrigger render={<IconButton icon={MoreIcon} label={label} size="sm" />} />
            <MenuPopup align="end">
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
      </ActionCell>
    </Row>
  );
}

function listed(servers: Server[]) {
  return servers.filter((s) => !forgetting(s));
}

export function Servers() {
  const { organization } = useOrganization();
  const navigate = useNavigate();
  const toast = useToast();
  const [servers, setServers] = useState<Server[]>();
  const [connections, setConnections] = useState<Connection[]>();
  const [providers, setProviders] = useState<Provider[]>();
  const [release, setRelease] = useState<AgentRelease>();
  const [loadError, setLoadError] = useState<ApiError | null>(null);
  const [attempt, setAttempt] = useState(0);
  const [missed, setMissed] = useState(0);
  const [failure, setFailure] = useState<Failure | null>(null);
  const [confirming, setConfirming] = useState<Confirming | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let cancelled = false;
    Promise.all([api.servers(organization.id), api.connections(organization.id), api.providers()])
      .then(([list, conns, catalog]) => {
        if (cancelled) return;
        setServers(listed(list.servers));
        setConnections(conns.connections);
        setProviders(catalog.providers);
      })
      .catch((err) => {
        if (cancelled) return;
        if (err instanceof ApiError && err.status === 401) {
          navigate("/login", { replace: true });
          return;
        }
        setLoadError(toApiError(err));
      });
    return () => {
      cancelled = true;
    };
  }, [organization.id, attempt, navigate]);

  useEffect(() => {
    let cancelled = false;
    api
      .agentRelease()
      .then((r) => !cancelled && setRelease(r))
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    const delay = servers?.some((s) => inProgress(s.status)) ? pollMs : servers?.some(awaitingAgent) ? agentPollMs : 0;
    if (!delay) return;
    let cancelled = false;
    const timer = setTimeout(() => {
      api
        .servers(organization.id)
        .then((list) => !cancelled && setServers(listed(list.servers)))
        .catch((err) => {
          if (cancelled) return;
          if (err instanceof ApiError && err.status === 401) {
            navigate("/login", { replace: true });
            return;
          }
          setMissed((n) => n + 1);
        });
    }, delay);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [servers, missed, organization.id, navigate]);

  async function confirm() {
    if (!confirming || busy) return;
    const { server: s, action } = confirming;
    setBusy(true);
    setFailure(null);
    try {
      if (action === "delete") {
        const updated = await api.deleteServer(organization.id, s.id);
        if (brought(s)) {
          setServers((list) => list?.filter((x) => x.id !== s.id));
          toast.add({ title: t("Removed {name} from deploykit", { name: s.name }) });
        } else {
          setServers((list) => list?.map((x) => (x.id === updated.id ? updated : x)));
          toast.add({ title: t("Deleting {name}", { name: s.name }) });
        }
      } else {
        await api.forgetServer(organization.id, s.id);
        setServers((list) => list?.filter((x) => x.id !== s.id));
        toast.add({ title: t("Removed {name} from deploykit", { name: s.name }) });
      }
      setConfirming(null);
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        navigate("/login", { replace: true });
        return;
      }
      setConfirming(null);
      setFailure({
        title: action === "delete" ? t("Couldn't delete {name}", { name: s.name }) : t("Couldn't remove {name}", { name: s.name }),
        error: toApiError(err),
      });
    } finally {
      setBusy(false);
    }
  }

  return (
    <ServersView
      organizationId={organization.id}
      role={organization.role}
      servers={servers}
      connections={connections}
      providers={providers}
      agentUrl={release?.url}
      loadError={loadError}
      onRetry={() => {
        setLoadError(null);
        setAttempt((n) => n + 1);
      }}
      failure={failure}
      confirming={confirming}
      busy={busy}
      onAsk={(c) => {
        setFailure(null);
        setConfirming(c);
      }}
      onConfirm={confirm}
      onCancel={() => !busy && setConfirming(null)}
    />
  );
}
