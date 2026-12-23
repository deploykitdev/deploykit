import type { ReactNode } from "react";
import { Button } from "../../components/Button";
import { Card, CardBody, CardFooter, CardHeader } from "../../components/Card";
import { cx } from "../../components/cx";
import { InviteIcon, SecretIcon } from "../../components/icons";
import { Link } from "../../components/Link";
import { LinkRow } from "../../components/LinkRow";
import { LogLines, type LogLine } from "../../components/LogLines";
import { PageHeader } from "../../components/PageHeader";
import { Pipeline, StepIcon, type RunStep, type StepState } from "../../components/Pipeline";
import { SetupSteps } from "../../components/SetupSteps";
import { StatusLabel } from "../../components/StatusLabel";
import { Time } from "../../components/Time";
import { formatClock, formatDuration } from "../../format";
import { at, now } from "../data";
import { downloadMB, install, parts, people, standing, template } from "./data";
import { BackupIcon } from "./icons";
import { AppIcon, Page, ServiceMark } from "./parts";

const started = at(13, 2, 46);
const seconds = (now.getTime() - started.getTime()) / 1000;

const steps: RunStep[] = [
  { name: "Images", state: "done", seconds: 47 },
  { name: "Volumes", state: "done", seconds: 1 },
  { name: "Databases", state: "running", seconds: 26, usual: 30 },
  { name: template.name, state: "waiting", usual: 25 },
  { name: "Domain", state: "waiting", usual: 8 },
];
const left = steps.reduce((sum, s) => (s.state === "done" ? sum : sum + (s.usual ?? 0) - (s.seconds ?? 0)), 0);

type Progress = { state: StepState; text: ReactNode; meta?: ReactNode };

const databasesStart = at(13, 3, 34);
const waiting: Progress = { state: "waiting", text: "Waiting" };
const progress: Record<string, { waits: string; pulled: number; start: Progress; health: Progress }> = {
  plausible_db: {
    waits: "Database, starts first",
    pulled: 14,
    start: { state: "done", text: formatClock(databasesStart, { seconds: true }) },
    health: { state: "done", text: "Healthy", meta: "in 4s" },
  },
  plausible_events_db: {
    waits: "Database, starts first",
    pulled: 47,
    start: { state: "done", text: formatClock(databasesStart, { seconds: true }) },
    health: { state: "running", text: "Checking", meta: "26s so far" },
  },
  plausible: { waits: "Web, starts after both databases", pulled: 22, start: waiting, health: waiting },
};

// Start order: whatever waits for nothing comes first.
const inOrder = [...parts].sort((a, b) => a.dependsOn.length - b.dependsOn.length);

const log: LogLine[] = [
  { time: at(13, 3, 34), text: "Started plausible_db and plausible_events_db.", tone: "status" },
  { time: at(13, 3, 38), text: "plausible_db is healthy: pg_isready accepts connections.", tone: "status" },
  { time: at(13, 3, 39), text: "Processing configuration file '/etc/clickhouse-server/config.xml'." },
  { time: at(13, 3, 39), text: "Merging configuration file '/etc/clickhouse-server/config.d/low-resources.xml'." },
  { time: at(13, 3, 41), text: "Logging information to /var/log/clickhouse-server/clickhouse-server.log" },
  { time: at(13, 3, 54), text: "plausible_events_db: GET /ping has no answer yet, attempt 4 of 20.", tone: "status" },
  { time: at(13, 3, 59), text: "plausible_events_db: GET /ping has no answer yet, attempt 5 of 20.", tone: "status" },
];

export function InstallingPage() {
  return (
    <Page tab="Overview" app={{ slug: "stats", name: install.name }}>
      <PageHeader
        documentTitle={install.name}
        title={
          <span className="flex items-center gap-3">
            <AppIcon name={template.name} />
            {install.name}
          </span>
        }
        status={<StatusLabel kind="running">Installing</StatusLabel>}
        facts={[
          `${template.name} ${template.version}`,
          <span key="server" className="font-mono">{install.server}</span>,
          <span key="domain" className="font-mono">{install.domain}</span>,
          people.marta.name,
          <>Started <Time date={started} now={now} /></>,
        ]}
        actions={<Button>Cancel install</Button>}
      />

      <div className="mt-6 grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_400px]">
        <div className="flex min-w-0 flex-col gap-6">
          <Card>
            <CardHeader title="Progress">
              {formatDuration(seconds)} so far, about {formatDuration(left)} left
            </CardHeader>
            <CardBody>
              <Pipeline steps={steps} />
            </CardBody>
            <ServiceGrid />
            <CardFooter className="justify-start" note={"If a service fails, the install stops, nothing becomes public, and you can retry it."} />
          </Card>
          <Card className="overflow-hidden">
            <CardHeader title="Log">
              <Link variant="card" to="#log">
                Open full log
              </Link>
            </CardHeader>
            <LogLines live lines={log} aria-label="Install log" />
          </Card>
        </div>

        <div className="flex flex-col gap-6">
          <Card>
            <CardHeader title="When it's live" />
            <CardBody>
              <SetupSteps
                current={-1}
                steps={[
                  { title: "Create the first account", summary: <>Open <span className="font-mono">{install.domain}</span> and register. Whoever registers first owns it.</> },
                  { title: "Add your site", summary: "Plausible gives you one script to put in its pages." },
                  { title: "First backup at 03:00", summary: "Both databases, then every night. Nothing to set up." },
                ]}
              />
            </CardBody>
          </Card>
          <Card>
            <CardHeader title="Meanwhile" />
            <p className="border-b border-line px-5 py-4 text-ui text-muted">You can leave this page. The install carries on, and a notification tells you when it's live.</p>
            <LinkRow icon={InviteIcon} to="#team">
              Invite people to Northwind
            </LinkRow>
            <LinkRow icon={SecretIcon} to="#Environment">
              Review its environment
            </LinkRow>
            <LinkRow icon={BackupIcon} to="#Backups">
              Review its backups
            </LinkRow>
          </Card>
        </div>
      </div>
    </Page>
  );
}

const columns = "grid grid-cols-[minmax(0,1fr)_112px_136px_104px_112px] gap-x-3 px-5";

function ServiceGrid() {
  return (
    <div role="table" aria-label="Services" className="text-ui">
      <div role="row" className={cx(columns, "h-9 items-center border-y border-line text-xs text-muted")}>
        {["Service", `Image, ${downloadMB} MB`, "Volume", "Start", "Health check"].map((label) => (
          <span key={label} role="columnheader">
            {label}
          </span>
        ))}
      </div>
      {inOrder.map((part) => {
        const p = progress[part.name];
        const [volume, second] = part.volumes;
        return (
          <div key={part.name} role="row" className={cx(columns, "h-16 items-start border-line pt-[13px] [&+&]:border-t")}>
            <div role="rowheader" className="flex min-w-0 gap-3">
              <ServiceMark kind={standing(part)} className="mt-1.5" />
              <div className="min-w-0">
                <p className="truncate font-mono text-sm font-medium">{part.name}</p>
                <p className="mt-0.5 truncate text-xs text-muted">{p.waits}</p>
              </div>
            </div>
            <StepCell state="done" text={`${part.downloadMB} MB`} meta={`in ${formatDuration(p.pulled)}`} />
            {volume ? (
              <StepCell state="done" text={<span className="font-mono">{volume.name}</span>} meta={second && <span className="font-mono">{second.name}</span>} />
            ) : (
              <span role="cell" className="text-muted">
                None
              </span>
            )}
            <StepCell {...p.start} />
            <StepCell {...p.health} />
          </div>
        );
      })}
    </div>
  );
}

function StepCell({ state, text, meta }: Progress) {
  return (
    <div role="cell" className="flex min-w-0 gap-1.5">
      <span className="flex h-5 items-center">
        <StepIcon state={state} />
      </span>
      <div className="min-w-0">
        <p className={cx("truncate", state === "waiting" ? "text-muted" : "text-fg", state === "running" && "font-medium")}>{text}</p>
        {meta && <p className="truncate text-xs text-muted">{meta}</p>}
      </div>
    </div>
  );
}
