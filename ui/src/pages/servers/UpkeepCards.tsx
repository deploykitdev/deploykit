import { useState, type ReactNode } from "react";
import type { AgentRelease, Job, OpenPort, Server, SSHKey, SSHLogin, Upkeep } from "../../api";
import { Alert } from "../../components/Alert";
import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { Card, CardFooter, CardHeader } from "../../components/Card";
import { Cell, DataTable, foldCell, foldTitle, HeaderCell, Row, RowTitle, TableBody, TableHead } from "../../components/DataTable";
import { EmptyState } from "../../components/EmptyState";
import { DownloadIcon, HealthyIcon, InfoIcon, PortIcon, SecurityIcon, SSHKeyIcon, WarningIcon } from "../../components/icons";
import { LinkRow } from "../../components/LinkRow";
import { LogFold } from "../../components/LogFold";
import { SkeletonGroup, SkeletonText } from "../../components/Skeleton";
import { StatusLabel } from "../../components/StatusLabel";
import { Time } from "../../components/Time";
import { formatWhen } from "../../format";
import { t } from "../../lang";
import { baselineFailures } from "./baseline";
import { BaselineCard } from "./BaselineCard";
import { listsAreOld, logLines, opensAShell, peoplesKeys, securityFirst, stepState, troubles } from "./upkeep";
import type { UpdatesRun, UpkeepState } from "./useUpkeep";

const packagesAtFirst = 10;
const portsNamed = 4;

function Note({ children }: { children: ReactNode }) {
  return <p className="px-4 py-3 text-ui text-muted sm:px-5">{children}</p>;
}

function Unread() {
  return <Note>{t("The agent couldn't read this. Its log on the server says why.")}</Note>;
}

function Loading({ label, rows }: { label: string; rows: number }) {
  return (
    <SkeletonGroup label={label}>
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} className="flex h-11 items-center border-t border-line px-4 first:border-t-0 sm:px-5">
          <SkeletonText width={i % 2 ? 140 : 200} className="w-full" />
        </div>
      ))}
    </SkeletonGroup>
  );
}

function NoReport({ connected, state, label, rows }: { connected: boolean; state: UpkeepState; label: string; rows: number }) {
  const why = connected ? state.error?.message : t("This shows while the agent is connected.");
  return why ? <Note>{why}</Note> : <Loading label={label} rows={rows} />;
}

export function UpkeepCard({ server, state, now, to }: { server: Server; state: UpkeepState; now: Date; to: string }) {
  const { report, run } = state;
  const installing = run?.job.state === "running";
  return (
    <Card>
      <CardHeader title={t("Upkeep")} />
      {baselineFailures(server).map((failure) => (
        <LinkRow key={failure} status="error" to={to}>
          {failure}
        </LinkRow>
      ))}
      {installing && (
        <LinkRow status="running" to={to}>
          {t("Installing updates")}
        </LinkRow>
      )}
      {report ? <UpkeepRows securityUpdates={server.securityUpdates} report={report} installing={installing} now={now} to={to} /> : <NoReport connected={server.connected} state={state} label={t("Loading upkeep")} rows={3} />}
    </Card>
  );
}

function UpkeepRows({ securityUpdates, report, installing, now, to }: { securityUpdates: boolean; report: Upkeep; installing: boolean; now: Date; to: string }) {
  const security = report.updates?.packages.filter((p) => p.security).length ?? 0;
  const others = (report.updates?.packages.length ?? 0) - security;
  const passwords = report.sshLogins?.filter((login) => login.password).length ?? 0;
  return (
    <>
      {report.rebootNeeded && (
        <LinkRow status="warning" to={to}>
          {t("Needs a reboot to finish updating")}
        </LinkRow>
      )}
      {!installing && report.updates && security > 0 && (
        <LinkRow {...(securityUpdates ? { icon: SecurityIcon } : { status: "warning" })} to={to}>
          {t("{n, plural, one {# security update} other {# security updates}} to install", { n: security })}
        </LinkRow>
      )}
      {!installing && others > 0 && (
        <LinkRow icon={DownloadIcon} to={to}>
          {security > 0
            ? t("{n, plural, one {# other update} other {# other updates}} to install", { n: others })
            : t("{n, plural, one {# update} other {# updates}} to install", { n: others })}
        </LinkRow>
      )}
      {!installing &&
        report.updates?.packages.length === 0 &&
        (listsAreOld(report.updates.checkedAt, now) ? (
          <LinkRow status="warning" to={to}>
            {t("Its package lists are out of date")}
          </LinkRow>
        ) : (
          <LinkRow status="healthy" to={to}>
            {t("Every package is up to date")}
          </LinkRow>
        ))}
      {!report.updates && (
        <LinkRow icon={InfoIcon} to={to}>
          {t("Its updates couldn't be read")}
        </LinkRow>
      )}
      {passwords > 0 && (
        <LinkRow status="warning" to={to}>
          {t("{n, plural, one {# account} other {# accounts}} can log in with a password", { n: passwords })}
        </LinkRow>
      )}
      <LinkRow icon={report.sshLogins ? SSHKeyIcon : InfoIcon} to={to}>
        {report.sshLogins
          ? t("{n, plural, =0 {No SSH key} one {# SSH key} other {# SSH keys}} can log in", { n: peoplesKeys(report.sshLogins) })
          : t("Who can log in couldn't be read")}
      </LinkRow>
      <LinkRow icon={report.ports ? PortIcon : InfoIcon} to={to}>
        {report.ports ? portsSummary(report.ports) : t("Its open ports couldn't be read")}
      </LinkRow>
    </>
  );
}

function portsSummary(open: OpenPort[]): string {
  const ports = [...new Set(open.map((p) => p.port))];
  if (ports.length === 0) return t("No port is open");
  if (ports.length > portsNamed) return t("{n, plural, one {# port is} other {# ports are}} open", { n: ports.length });
  return t("{n, plural, one {Port} other {Ports}} {ports} open", { n: ports.length, ports: ports.join(", ") });
}

export function UpkeepTab({
  server,
  release,
  admin,
  state,
  now,
  onSecurityUpdates,
}: {
  server: Server;
  release?: AgentRelease;
  admin: boolean;
  state: UpkeepState;
  now: Date;
  onSecurityUpdates?: (on: boolean) => void;
}) {
  const { report } = state;
  const { connected } = server;
  return (
    <>
      {report?.rebootNeeded && (
        <Alert status="warning" title={t("A reboot is needed")}>
          {report.rebootPackages.length > 0
            ? t("Updates are installed that only take effect after one: {packages}.", { packages: report.rebootPackages.join(", ") })
            : t("Updates are installed that only take effect after one.")}
        </Alert>
      )}
      <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_400px]">
        <UpdatesCard state={state} connected={connected} now={now} />
        <div className="flex min-w-0 flex-col gap-6">
          <BaselineCard server={server} release={release} admin={admin} now={now} onSecurityUpdates={onSecurityUpdates} />
          <SSHAccessCard state={state} connected={connected} />
          <PortsCard state={state} connected={connected} />
        </div>
      </div>
    </>
  );
}

function runName(job: Job, now: Date): string {
  const when = formatWhen(new Date(job.createdAt), now);
  switch (job.state) {
    case "running":
      return t("Installing updates");
    case "succeeded":
      return t("Last install, {when}", { when });
    case "lost":
      return t("Install interrupted, {when}", { when });
    default:
      return t("Install failed, {when}", { when });
  }
}

function RunLog({ run: { job, output }, now }: { run: UpdatesRun; now: Date }) {
  const lines = logLines(output);
  const ended = job.endedAt ? Date.parse(job.endedAt) : now.getTime();
  return (
    <LogFold
      key={job.id}
      className="border-b border-line last:border-b-0"
      steps={[{ name: runName(job, now), state: stepState(job), seconds: (ended - Date.parse(job.createdAt)) / 1000, warnings: job.state === "succeeded" ? troubles(lines) : 0, lines }]}
    />
  );
}

function UpdatesCard({ state, connected, now }: { state: UpkeepState; connected: boolean; now: Date }) {
  const [all, setAll] = useState(false);
  const { report, run } = state;
  const installing = run?.job.state === "running";
  const updates = report?.updates;
  const packages = securityFirst(updates?.packages ?? []);
  const shown = all ? packages : packages.slice(0, packagesAtFirst);
  let body: ReactNode;
  if (installing) body = null;
  else if (!report) body = <NoReport connected={connected} state={state} label={t("Loading updates")} rows={6} />;
  else if (!updates) body = <Unread />;
  else if (packages.length === 0 && listsAreOld(updates.checkedAt, now))
    body = (
      <EmptyState icon={WarningIcon} title={t("The package lists are out of date")}>
        {updates.checkedAt
          ? t("They were last fetched {when}, so newer updates don't show. Installing updates fetches them first.", { when: formatWhen(new Date(updates.checkedAt), now) })
          : t("This server hasn't fetched any, so its updates don't show. Installing updates fetches them first.")}
      </EmptyState>
    );
  else if (packages.length === 0)
    body = <EmptyState icon={HealthyIcon} title={t("Every package is up to date")} />;
  else
    body = (
      <>
        <DataTable className="sm:table-fixed">
          <TableHead>
            <HeaderCell className="sm:w-[36%]">{t("Package")}</HeaderCell>
            <HeaderCell className={foldCell}>{t("Installed")}</HeaderCell>
            <HeaderCell className={foldCell}>{t("Available")}</HeaderCell>
            <HeaderCell className="w-24">
              <span className="sr-only">{t("Kind")}</span>
            </HeaderCell>
          </TableHead>
          <TableBody>
            {shown.map((p) => (
              <Row key={p.name} className="sm:h-11!">
                <Cell className={foldTitle}>
                  <RowTitle mono title={p.name} folded={[<span className="font-mono">{p.available}</span>]} />
                </Cell>
                <Cell className={foldCell}>
                  <span className="block truncate font-mono text-xs text-muted">{p.installed ?? t("New")}</span>
                </Cell>
                <Cell className={foldCell}>
                  <span className="block truncate font-mono text-xs">{p.available}</span>
                </Cell>
                <Cell align="right">{p.security && <Badge>{t("Security")}</Badge>}</Cell>
              </Row>
            ))}
          </TableBody>
        </DataTable>
        {packages.length > packagesAtFirst && (
          <CardFooter>
            <Button onClick={() => setAll(!all)}>{all ? t("Show fewer") : t("{n, plural, other {Show all #}}", { n: packages.length })}</Button>
          </CardFooter>
        )}
      </>
    );
  return (
    <Card>
      <CardHeader title={t("Updates")}>
        {updates?.checkedAt && !installing && <Time date={new Date(updates.checkedAt)} now={now} label={(time) => t("Package lists from {time}", { time })} />}
      </CardHeader>
      {run && <RunLog run={run} now={now} />}
      {body}
    </Card>
  );
}

function SSHAccessCard({ state, connected }: { state: UpkeepState; connected: boolean }) {
  const { report } = state;
  let body: ReactNode;
  if (!report) body = <NoReport connected={connected} state={state} label={t("Loading SSH access")} rows={3} />;
  else if (!report.sshLogins) body = <Unread />;
  else if (report.sshLogins.length === 0) body = <Note>{t("Nobody can log in over SSH.")}</Note>;
  else body = report.sshLogins.map((login) => <LoginRows key={login.user} login={login} />);
  return (
    <Card>
      <CardHeader title={t("SSH access")} />
      {body}
    </Card>
  );
}

function LoginRows({ login }: { login: SSHLogin }) {
  return (
    <section aria-label={login.user} className="border-t border-line first-of-type:border-t-0">
      <h3 className="flex h-9 items-center bg-page px-4 font-mono text-xs font-medium sm:px-5">{login.user}</h3>
      <ul>
        {login.password && (
          <li className="flex h-11 items-center border-t border-line px-4 sm:px-5">
            <StatusLabel kind="warning">{t("Can log in with a password")}</StatusLabel>
          </li>
        )}
        {login.keys.map((key, i) => (
          <KeyRow key={i} sshKey={key} />
        ))}
      </ul>
    </section>
  );
}

function KeyRow({ sshKey: key }: { sshKey: SSHKey }) {
  return (
    <li className="flex h-14 flex-col justify-center border-t border-line px-4 sm:px-5">
      <p className="flex items-center gap-2 text-ui">
        <span className="truncate font-medium">{key.deploykit ? t("deploykit's own key") : key.comment || t("Unnamed key")}</span>
        {!opensAShell(key) && !key.deploykit && <Badge>{t("One command only")}</Badge>}
      </p>
      <p className="mt-0.5 truncate font-mono text-xs text-muted">
        {key.type} {key.fingerprint}
      </p>
    </li>
  );
}

function PortsCard({ state, connected }: { state: UpkeepState; connected: boolean }) {
  const { report } = state;
  let body: ReactNode;
  if (!report) body = <NoReport connected={connected} state={state} label={t("Loading open ports")} rows={3} />;
  else if (!report.ports) body = <Unread />;
  else if (report.ports.length === 0) body = <Note>{t("Nothing listens for connections from outside.")}</Note>;
  else
    body = (
      <>
        <ul>
          {report.ports.map((p) => (
            <li key={`${p.port} ${p.address}`} className="flex h-11 items-center gap-3 border-t border-line px-4 text-ui first:border-t-0 sm:px-5">
              <span className="w-14 shrink-0 font-mono tabular-nums">{p.port}</span>
              <span className="min-w-0 flex-1 truncate font-mono text-muted">{p.process ?? "—"}</span>
              {p.address && <span className="truncate font-mono text-xs text-muted">{t("on {address}", { address: p.address })}</span>}
            </li>
          ))}
        </ul>
        <CardFooter note={t("A firewall outside the server may still block these.")} />
      </>
    );
  return (
    <Card>
      <CardHeader title={t("Open ports")}>{report?.ports && report.ports.length > 0 && t("TCP")}</CardHeader>
      {body}
    </Card>
  );
}
