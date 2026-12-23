import { Fragment } from "react";
import { Link as RouterLink } from "react-router";
import { AppLogo } from "../../../components/AppLogo";
import { AttentionList, sortAttention, type AttentionItem } from "../../../components/AttentionList";
import { buttonClass } from "../../../components/Button";
import { CalendarHeatmap, dayKey, parseDay } from "../../../components/CalendarHeatmap";
import { formatClock, formatDate, formatWhen } from "../../../format";
import { Card, CardFooter, CardHeader } from "../../../components/Card";
import { cx } from "../../../components/cx";
import { Cell, DataTable, HeaderCell, Row, TableBody, TableHead } from "../../../components/DataTable";
import { AddIcon, ErrorIcon, OpenIcon, WarningIcon } from "../../../components/icons";
import { Link } from "../../../components/Link";
import { PageHeader } from "../../../components/PageHeader";
import { SegmentedProgress } from "../../../components/Progress";
import { Stat } from "../../../components/Stat";
import { StatusLabel, type StatusKind } from "../../../components/StatusLabel";
import { Time } from "../../../components/Time";
import { Tooltip } from "../../../components/Tooltip";
import { now } from "../../data";
import { AppIcon } from "../../manage/AppIcon";
import { backups, disk, memory, type ListedApp } from "../../manage/fixtures";
import { Columns, Mono, Shell } from "../../manage/shell";
import { usePaths } from "../../routes";
import { sharedTeam, type Install, type Team } from "./team";
import { serverStatus, type Health, type TeamEvent } from "../fixtures";

// Every part reads from view(team, quiet), so the quiet day is the same page
// with the problems taken away, and the large team the same page with more
// rows.

const FEED_ROWS = 6;
/** The apps table's rows: what the Activity card beside it holds. A degraded app is never cut. */
const TABLE_ROWS = 9;
/** The most problems the list above the stats shows; the rest wait behind its link. */
const ATTENTION_ROWS = 5;
/** An app deployed this many times today shows as one line in the feed. */
const GROUP_AT = 2;

const isToday = (d: Date) => d.toDateString() === now.toDateString();

/**
 * groupDeploys folds today's good deployments of a busy app into one line at
 * its latest, so the feed shows what changed rather than how often. A failed
 * deployment always keeps its own line.
 */
function groupDeploys(events: TeamEvent[]): TeamEvent[] {
  const folds = (e: TeamEvent) => e.kind === "deploy" && isToday(e.at) && e.state.kind !== "error";
  const counts = new Map<string, number>();
  for (const e of events) if (folds(e) && e.app) counts.set(e.app, (counts.get(e.app) ?? 0) + 1);
  const seen = new Set<string>();
  return events.flatMap((e) => {
    const n = e.app ? (counts.get(e.app) ?? 0) : 0;
    if (!folds(e) || n < GROUP_AT) return [e];
    if (seen.has(e.app!)) return [];
    seen.add(e.app!);
    return [{ ...e, title: `${e.title}, ${n} today` }];
  });
}

function lastDeployOn(team: Team, server: string, before: Date): { name?: string; at: Date } | undefined {
  const event = team.events.find((e) => e.kind === "deploy" && e.server === server && e.at < before && e.state.kind !== "error");
  const times = team.apps.filter((a) => a.server === server && a.deployed < before).map((a) => a.deployed.getTime());
  const older = times.length ? new Date(Math.max(...times)) : undefined;
  if (event && (!older || event.at >= older)) return { name: event.title.match(/^\S+ #\d+/)?.[0], at: event.at };
  return older && { at: older };
}

/** Within this long after an app's own deploy, its failure reads as caused by that deploy. */
const SUSPECT_WITHIN = 2 * 60 * 60_000;

const buildOf = (e: TeamEvent) => e.title.match(/#\d+/)?.[0];

function spanWords(ms: number) {
  const m = Math.max(1, Math.round(ms / 60_000));
  return m < 60 ? `${m} min` : `${Math.floor(m / 60)} h ${m % 60} min`;
}

function dayWords(d: Date) {
  const days = Math.round((new Date(now).setHours(0, 0, 0, 0) - new Date(d).setHours(0, 0, 0, 0)) / 86_400_000);
  if (days === 1) return "yesterday";
  if (days < 7) return d.toLocaleDateString("en-GB", { weekday: "short" });
  return formatDate(d, now);
}

/**
 * What the deploy history says about a failure, most telling first: the app's
 * own deploy shortly before it, else the last deploy on its server; then a
 * redeploy since that didn't fix it.
 */
function causeOf(team: Team, app: ListedApp, since: Date): string | undefined {
  const deploys = team.events.filter((e) => e.kind === "deploy" && e.app === app.name);
  const own = deploys.find((e) => e.at < since && e.state.kind !== "error");
  const redeploy = deploys.find((e) => e.at > since);
  const facts: string[] = [];
  if (own && since.getTime() - own.at.getTime() <= SUSPECT_WITHIN) {
    facts.push(`Failing ${spanWords(since.getTime() - own.at.getTime())} after ${buildOf(own) ?? "its deploy"}`);
  } else {
    const last = lastDeployOn(team, app.server, since);
    if (last && isToday(last.at)) facts.push(last.name ? `${last.name} deployed on its server at ${formatClock(last.at)}` : `Last deploy on its server ${formatClock(last.at)}`);
    else if (last) facts.push(`No deploy on its server since ${dayWords(last.at)}`);
  }
  if (redeploy) facts.push(redeploy.state.kind === "error" ? `Redeploy ${buildOf(redeploy) ?? `at ${formatClock(redeploy.at)}`} failed too` : `Redeployed ${formatClock(redeploy.at)}, still failing`);
  else if (app.deployed > since) facts.push(`Redeployed ${formatWhen(app.deployed, now)}, still failing`);
  return facts.length ? facts.join(". ") : undefined;
}

function servicesDown(app: ListedApp) {
  const down = Math.max(1, app.parts.filter((p) => p.state !== "running").length);
  return `${down} of ${app.parts.length} ${app.parts.length === 1 ? "service" : "services"} down`;
}

type TableRow = { kind: "app"; app: ListedApp } | { kind: "install"; install: Install };

// A degraded app is a warning everywhere it shows: the table, the stat, the list and the feed.
// Red is for what has failed outright, such as a backup.
const degraded = { kind: "warning" as StatusKind, label: "Degraded" };

function view(team: Team, quiet: boolean) {
  const healthy = (a: ListedApp) => quiet || !team.problems[a.slug];
  const sick = team.apps.filter((a) => !healthy(a));
  const servers = team.servers.map((s) => ({ server: s, status: quiet ? { kind: "healthy" as StatusKind, label: "Healthy" } : serverStatus(s) }));
  const unhealthyServers = servers.filter((s) => s.status.kind !== "healthy");
  const failedBackups = quiet ? [] : team.backup.failed;
  const problems = sick.length + unhealthyServers.length + failedBackups.length;
  // Each stat names its one problem; once any has two, it counts them and the list above names them all.
  const listed = sick.length >= 2 || unhealthyServers.length >= 2 || failedBackups.length >= 2;
  const latest = [...team.apps.filter(healthy)].sort((a, b) => b.deployed.getTime() - a.deployed.getTime());
  const rows: TableRow[] = [...sick.map((app) => ({ kind: "app" as const, app })), ...team.installs.map((install) => ({ kind: "install" as const, install })), ...latest.map((app) => ({ kind: "app" as const, app }))];
  // When apps are left out, the last row gives way to a footer that says how many, so the card keeps its height.
  const shown = rows.slice(0, Math.max(rows.length > TABLE_ROWS ? TABLE_ROWS - 1 : TABLE_ROWS, sick.length));
  return {
    healthy,
    sick,
    failedBackups,
    unhealthyServers,
    health: (a: ListedApp): Health[] => (quiet ? team.health[a.slug].map(() => "up") : team.health[a.slug]),
    healthyCount: team.apps.length - sick.length,
    // Problems, then installs, then the latest deployed, as many as the Activity card beside it holds.
    rows: shown,
    hiddenApps: team.apps.length - shown.filter((r) => r.kind === "app").length,
    verdict: problems
      ? { kind: (failedBackups.length ? "error" : "warning") as StatusKind, label: `${problems} ${problems === 1 ? "thing needs" : "things need"} you` }
      : { kind: "healthy" as StatusKind, label: "All healthy" },
    forecast: quiet ? { ...team.forecast, days: 140, leftGB: 98, gbPerDay: 0.7 } : team.forecast,
    servers,
    listed,
    // The install has its own row in Apps, and a restart that didn't help adds nothing to the failure before it.
    // Anything that went wrong drops out when the day is quiet, failed deployments too;
    // the page drops the problems the list above shows.
    events: team.events
      .filter(
        (e) =>
          e.kind !== "install" &&
          e.kind !== "restart" &&
          !(quiet && (e.state.kind === "error" || e.state.kind === "warning")),
      )
      .map((e) => (e.kind === "unhealthy" ? { ...e, state: degraded } : e)),
  };
}

const healthWords: Record<Health, string> = { up: "Healthy", degraded: "Degraded", down: "Down" };
const healthFill: Record<Health, string> = { up: "bg-control", degraded: "bg-warning", down: "bg-error" };
const hourLabel = (i: number) => `${String((i + 14) % 24).padStart(2, "0")}:00`;

function HealthStrip({ hours, name }: { hours: Health[]; name: string }) {
  const bad = hours.findIndex((h) => h !== "up");
  const summary = bad < 0 ? `${name} healthy for all of the last 24 hours` : `${name} ${healthWords[hours[bad]].toLowerCase()} since ${hourLabel(bad)}`;
  return (
    <div role="img" aria-label={summary} className="flex h-3 items-stretch gap-0.5">
      {hours.map((h, i) => (
        <Tooltip key={i} content={`${hourLabel(i)}, ${healthWords[h]}`}>
          <span className={cx("w-[3px] rounded-[1px]", healthFill[h])} />
        </Tooltip>
      ))}
    </div>
  );
}

const machineFor = (team: Team) =>
  new RegExp(`(${[...team.servers.map((s) => s.name), ...Object.values(team.problems).map((p) => p.service), "\\b[a-z-]+ #\\d+"].join("|")})`, "g");

function Sentence({ text, machine }: { text: string; machine: RegExp }) {
  return (
    <>
      {text.split(machine).map((part, i) => (i % 2 ? <Mono key={i}>{part}</Mono> : <Fragment key={i}>{part}</Fragment>))}
    </>
  );
}

function FeedLine({ event, machine }: { event: TeamEvent; machine: RegExp }) {
  return (
    <li className="flex h-11 items-center gap-3 border-line px-5 [&+&]:border-t">
      <Tooltip content={event.state.label}>
        <StatusLabel kind={event.state.kind}>
          <span className="sr-only">{event.state.label}</span>
        </StatusLabel>
      </Tooltip>
      <p className="min-w-0 flex-1 truncate text-ui">
        <Sentence text={event.title} machine={machine} />
      </p>
      <span className="text-ui whitespace-nowrap text-muted">
        <Time date={event.at} now={now} />
      </span>
    </li>
  );
}

const deployWords = (n: number) => `${n === 0 ? "No" : n.toLocaleString("en-GB")} ${n === 1 ? "deployment" : "deployments"}`;

function AppName({ app, team }: { app: ListedApp; team: Team }) {
  const paths = usePaths();
  const update = team.update;
  const name = team.drawn.has(app.slug) ? <Link to={paths.app(app.slug)}>{app.name}</Link> : <span className="font-medium">{app.name}</span>;
  return (
    <div className="flex min-w-0 items-center gap-3">
      <AppIcon app={app} />
      <div className="min-w-0">
        <p className="truncate text-sm">{name}</p>
        {update && app.slug === update.slug && (
          <RouterLink to={paths.update} className="inline-flex items-center gap-0.5 text-xs text-muted transition-colors duration-100 hover:text-fg">
            Update to {update.to}
            <OpenIcon aria-hidden className="size-3.5" />
          </RouterLink>
        )}
      </div>
    </div>
  );
}

/** The Monday 19 weeks before the last day's week: the 20 weeks the side column holds. */
function sideFromOf(days: { date: string }[]) {
  const last = parseDay(days[days.length - 1].date);
  return dayKey(new Date(last.getFullYear(), last.getMonth(), last.getDate() - ((last.getDay() + 6) % 7) - 19 * 7));
}

export function Home({ team = sharedTeam, quiet = false }: { team?: Team; quiet?: boolean }) {
  const paths = usePaths();
  const v = view(team, quiet);
  const machine = machineFor(team);
  const unhealthyServers = v.unhealthyServers;
  const backup = quiet ? { ...team.backup, done: team.backup.total, failed: [] } : team.backup;
  const sideFrom = sideFromOf(team.deploys);
  const sideTotal = team.deploys.filter((d) => d.date >= sideFrom).reduce((sum, d) => sum + d.value, 0);
  const today = team.deploys[team.deploys.length - 1].value;

  const diskPct = (s: (typeof team.servers)[number]) => Math.round((s.diskUsedGB / s.diskGB) * 100);
  const memoryPct = (s: (typeof team.servers)[number]) => Math.round((s.memoryUsedMB / s.memoryMB) * 100);
  // The server whose disk fills first leads, when it is one with a problem; then the fullest.
  const worst =
    unhealthyServers.find((s) => s.server.name === v.forecast.server) ?? [...unhealthyServers].sort((a, b) => diskPct(b.server) - diskPct(a.server))[0];
  const failed = v.failedBackups;
  // The problem that has gone on longest, for the Apps stat once it only counts them.
  const oldest = [...v.sick].sort((a, b) => team.problems[a.slug].since.getTime() - team.problems[b.slug].since.getTime())[0];

  // Each stat names its problem while it has one, and counts them from two, when the list above names them.
  const appsStat =
    v.sick.length === 0 ? (
      <Stat label="Apps healthy" value={v.healthyCount} unit={`of ${team.apps.length}`} period="All checks passing" />
    ) : v.sick.length === 1 ? (
      <Stat
        label="Apps healthy"
        value={v.healthyCount}
        unit={`of ${team.apps.length}`}
        comparison={{
          text: (
            <>
              <Mono>{team.problems[oldest.slug].service}</Mono> is unhealthy
            </>
          ),
          icon: WarningIcon,
          status: "warning",
        }}
        period={
          <>
            Since <Time date={team.problems[oldest.slug].since} now={now} />
            {causeOf(team, oldest, team.problems[oldest.slug].since) && <>. {causeOf(team, oldest, team.problems[oldest.slug].since)}</>}
          </>
        }
        fix={
          <Link variant="fix" to={paths.app(oldest.slug)}>
            View {oldest.name}
          </Link>
        }
      />
    ) : (
      <Stat
        label="Apps healthy"
        value={v.healthyCount}
        unit={`of ${team.apps.length}`}
        comparison={{ text: `${v.sick.length} degraded`, icon: WarningIcon, status: "warning" }}
        period={
          <>
            Longest is {oldest.name}, since <Time date={team.problems[oldest.slug].since} now={now} />
          </>
        }
        fix={
          <Link variant="fix" to={paths.apps}>
            View all {v.sick.length}
          </Link>
        }
      />
    );

  // Servers as one stat, when the Servers card gives way: the server near a limit is its comparison.
  const serversStat = (
    <Stat
      label="Servers healthy"
      value={team.servers.length - unhealthyServers.length}
      unit={`of ${team.servers.length}`}
      comparison={
        !worst
          ? undefined
          : unhealthyServers.length > 1
            ? { text: `${unhealthyServers.length} near a limit`, icon: WarningIcon, status: "warning" }
            : { text: <><Mono>{worst.server.name}</Mono> {worst.status.label.toLowerCase()}</>, icon: WarningIcon, status: "warning" }
      }
      period={
        !worst
          ? `Disks fill in ${v.forecast.days} days at the earliest`
          : worst.server.name === v.forecast.server
            ? unhealthyServers.length > 1
              ? <>Fullest is <Mono>{worst.server.name}</Mono>, full in {v.forecast.days} days</>
              : `Full in ${v.forecast.days} days, growing ${v.forecast.gbPerDay} GB a day`
            : unhealthyServers.length > 1
              ? <>Fullest is <Mono>{worst.server.name}</Mono>, at {diskPct(worst.server)}%</>
              : worst.status.label
      }
      fix={
        worst ? (
          <Link variant="fix" to={paths.servers}>
            View servers
          </Link>
        ) : undefined
      }
    />
  );

  const backupsStat = (
    <Stat
      label="Backups"
      value={backup.done}
      unit={`of ${backup.total} volumes`}
      comparison={
        failed.length
          ? { text: failed.length > 1 ? `${failed.length} failed` : <><Mono>{failed[0].volume}</Mono> failed</>, icon: ErrorIcon, status: "error" }
          : undefined
      }
      period={
        <>
          Done at <Time date={backup.at} now={now} />, {disk(backup.sizeGB)}, kept {backups.kept}
        </>
      }
      fix={
        failed.length ? (
          <Link variant="fix" to={paths.activity}>
            View backups
          </Link>
        ) : undefined
      }
    />
  );

  const warnedAt = (server: string) => team.events.find((e) => e.kind === "warning" && e.server === server)?.at ?? now;
  const attention: AttentionItem[] = v.listed
    ? [
        ...v.sick.map((app): AttentionItem => {
          const p = team.problems[app.slug];
          const cause = causeOf(team, app, p.since);
          return {
            id: `app-${app.name}`,
            kind: "warning",
            title: (
              <>
                <Mono>{p.service}</Mono> in {app.name} is unhealthy
              </>
            ),
            description: cause ? `${servicesDown(app)}. ${cause}.` : `${servicesDown(app)}.`,
            since: p.since,
            action: { label: `View ${app.name}`, to: paths.app(app.slug) },
          };
        }),
        ...unhealthyServers.map(({ server, status }): AttentionItem => {
          const onDisk = status.label.startsWith("Disk");
          const forecast = server.name === v.forecast.server;
          return {
            id: `server-${server.name}`,
            kind: "warning",
            // Visitors notice a degraded app now; a disk only when it fills, the soonest first.
            rank: forecast ? 1 : 2,
            title: (
              <>
                <Mono>{server.name}</Mono> {onDisk ? `disk is ${diskPct(server)}% full` : `memory is ${memoryPct(server)}% used`}
              </>
            ),
            description: !onDisk
              ? `${memory(server.memoryUsedMB)} of ${memory(server.memoryMB)} used. The warning starts at 80%.`
              : forecast
                ? `Full in ${v.forecast.days} days at ${v.forecast.gbPerDay} GB a day.`
                : `${server.diskUsedGB} of ${server.diskGB} GB used. The warning starts at 80%.`,
            since: warnedAt(server.name),
            action: { label: "View servers", to: paths.servers },
          };
        }),
        ...failed.map(
          (f): AttentionItem => ({
            id: `backup-${f.app}`,
            kind: "error",
            title: (
              <>
                Backup of <Mono>{f.volume}</Mono> failed
              </>
            ),
            description: `The other ${backup.done} volumes were backed up. ${f.app} has no copy from last night.`,
            since: team.events.find((e) => e.kind === "backup" && e.state.kind === "error")?.at ?? backup.at,
            action: { label: "View backups", to: paths.activity },
          }),
        ),
      ]
    : [];

  // The list cuts only when that hides two or more: one more row costs less than a link to it.
  const attentionLimit = attention.length > ATTENTION_ROWS + 1 ? ATTENTION_ROWS : undefined;
  const listedIds = new Set(sortAttention(attention).slice(0, attentionLimit).map((item) => item.id));
  const problemOf = (e: TeamEvent) =>
    e.kind === "unhealthy" ? `app-${e.app}` : e.kind === "warning" ? `server-${e.server}` : e.kind === "backup" && e.state.kind === "error" ? `backup-${e.app}` : undefined;
  // A problem the list shows leaves the feed; one it leaves out stays, so every problem shows somewhere.
  const feed = groupDeploys(v.events.filter((e) => !listedIds.has(problemOf(e) ?? ""))).slice(0, FEED_ROWS);

  const activityCard = (
    <Card>
      <CardHeader title="Activity">
        <Link variant="card" to={paths.activity}>
          All activity
        </Link>
      </CardHeader>
      <div className="border-b border-line p-5">
        <CalendarHeatmap
          data={team.deploys}
          from={sideFrom}
          label="Deployments since August"
          format={deployWords}
          // Green says the team ships well; on a day with a list of problems it would argue with the list.
          tone={v.listed ? "mono" : "color"}
          href={(day) => `${paths.activity}?day=${day}`}
          note={
            <>
              <span className="font-medium text-fg tabular-nums">{today}</span> today ·{" "}
              <span className="font-medium text-fg tabular-nums">{sideTotal.toLocaleString("en-GB")}</span> since Aug
            </>
          }
        />
      </div>
      <ul>
        {feed.map((e) => (
          <FeedLine key={`${e.kind}-${e.title}-${e.at.getTime()}`} event={e} machine={machine} />
        ))}
      </ul>
    </Card>
  );

  return (
    <Shell tab="Overview">
      <PageHeader
        title="Overview"
        status={<StatusLabel kind={v.verdict.kind}>{v.verdict.label}</StatusLabel>}
        actions={
          <>
            <RouterLink to={paths.catalog} className={buttonClass()}>
              Browse catalog
            </RouterLink>
            <RouterLink to={paths.newApp} className={buttonClass({ variant: "primary" })}>
              <AddIcon aria-hidden />
              New app
            </RouterLink>
          </>
        }
      />

      {v.listed && (
        <Card className="mt-6">
          <CardHeader title="Needs attention">
            {attentionLimit ? (
              <Link variant="card" to={paths.activity}>
                All {attention.length} open
              </Link>
            ) : (
              `${attention.length} open`
            )}
          </CardHeader>
          <AttentionList items={attention} now={now} limit={attentionLimit} />
        </Card>
      )}
      <Card className="mt-6 grid grid-cols-1 divide-line *:border-line max-lg:divide-y lg:grid-cols-3 lg:divide-x">
        {appsStat}
        {serversStat}
        {backupsStat}
      </Card>

      <Columns
        main={
          <Card>
            <CardHeader title="Apps">
              <Link variant="card" to={paths.apps}>
                All {team.apps.length} apps
              </Link>
            </CardHeader>
            <DataTable>
              <TableHead>
                <HeaderCell className="w-28">Status</HeaderCell>
                <HeaderCell>App</HeaderCell>
                <HeaderCell className="w-28">Server</HeaderCell>
                <HeaderCell className="w-[134px]">Last 24 hours</HeaderCell>
                <HeaderCell align="right" className="w-20">
                  Uptime 30d
                </HeaderCell>
                <HeaderCell align="right" className="w-28">
                  Deployed
                </HeaderCell>
                <HeaderCell align="right" className="w-20">
                  Memory
                </HeaderCell>
              </TableHead>
              <TableBody>
                {v.rows.map((row) =>
                  row.kind === "install" ? (
                    <InstallRow key={row.install.slug} install={row.install} />
                  ) : (
                    <AppRow key={row.app.slug} app={row.app} team={team} healthy={v.healthy(row.app)} hours={v.health(row.app)} />
                  ),
                )}
              </TableBody>
            </DataTable>
            {v.hiddenApps > 0 && <CardFooter className="justify-start" note={`${v.hiddenApps} more ${v.hiddenApps === 1 ? "app" : "apps"}, all healthy`} />}
          </Card>
        }
        side={activityCard}
      />

    </Shell>
  );
}

function AppRow({ app, team, healthy, hours }: { app: ListedApp; team: Team; healthy: boolean; hours: Health[] }) {
  return (
    <Row style={{ height: 48 }}>
      <Cell>{healthy ? <StatusLabel kind="healthy">Healthy</StatusLabel> : <StatusLabel kind={degraded.kind}>{degraded.label}</StatusLabel>}</Cell>
      <Cell className="max-w-0">
        <AppName app={app} team={team} />
      </Cell>
      <Cell className="text-muted">
        <Mono>{app.server}</Mono>
      </Cell>
      <Cell>
        <HealthStrip hours={hours} name={app.name} />
      </Cell>
      <Cell align="right">{team.uptime[app.slug].toFixed(2)}%</Cell>
      <Cell align="right" className="text-muted">
        <Time date={app.deployed} now={now} />
      </Cell>
      <Cell align="right" className="text-muted">
        {memory(app.memoryMB)}
      </Cell>
    </Row>
  );
}

function InstallRow({ install }: { install: Install }) {
  const paths = usePaths();
  return (
    <Row style={{ height: 48 }}>
      <Cell>
        <StatusLabel kind="running">Installing</StatusLabel>
      </Cell>
      <Cell className="max-w-0">
        <div className="flex min-w-0 items-center gap-3">
          <AppLogo name={install.app} template={install.template} />
          <span className="truncate text-sm">
            {install.slug === "stats" ? <Link to={paths.installing}>{install.app}</Link> : <span className="font-medium">{install.app}</span>}
          </span>
        </div>
      </Cell>
      <Cell className="text-muted">
        <Mono>{install.server}</Mono>
      </Cell>
      <Cell>
        <SegmentedProgress
          steps={install.steps}
          current={install.done}
          label={<span className="text-xs text-muted">{install.step}</span>}
          detail={
            <span className="text-xs">
              {install.done + 1} of {install.steps.length}
            </span>
          }
          className="w-[118px]"
        />
      </Cell>
      <Cell align="right" className="text-muted">
        —
      </Cell>
      <Cell align="right" className="whitespace-nowrap text-muted">
        {install.left} left
      </Cell>
      <Cell align="right" className="text-muted">
        —
      </Cell>
    </Row>
  );
}
