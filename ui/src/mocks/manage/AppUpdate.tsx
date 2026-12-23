import type { ReactNode } from "react";
import { BackLink } from "../../components/BackLink";
import { Button } from "../../components/Button";
import { Card, CardBody, CardFooter, CardHeader } from "../../components/Card";
import { cx } from "../../components/cx";
import { Cell, DataTable, HeaderCell, Row, RowTitle, TableBody, TableHead } from "../../components/DataTable";
import { ExternalIcon } from "../../components/icons";
import { KeyValueList } from "../../components/KeyValueList";
import { Link } from "../../components/Link";
import { PageHeader } from "../../components/PageHeader";
import type { RunStep } from "../../components/Pipeline";
import { Timeline } from "../../components/Timeline";
import { Time } from "../../components/Time";
import { formatDuration } from "../../format";
import { daysAgo, now, plausible as app } from "../data";
import { usePaths } from "../routes";
import { backups, disk, released, updatePlan } from "./fixtures";
import { Columns, Mono, Shell } from "./shell";

const version = { from: "2.1.4", to: "2.2.0" };
const volumes = app.services.flatMap((s) => s.volumes ?? []);
const copied = volumes.filter((v) => v.backup).sort((a, b) => b.sizeGB - a.sizeGB);
const copiedGB = copied.reduce((sum, v) => sum + v.sizeGB, 0);
const changing = updatePlan.filter((p) => p.next !== p.service.tag);
// What changes leads; what stays is the reassurance under it.
const plan = [...updatePlan].sort((a, b) => Number(changing.includes(b)) - Number(changing.includes(a)));

const steps: (RunStep & { offline?: boolean; usual: number })[] = [
  { name: "Back up", state: "waiting", usual: 40, summary: <>Copies {copied.map((v, i) => <span key={v.name}>{i > 0 && " and "}<Mono>{v.name}</Mono></span>)}, {disk(copiedGB)}, to <Mono>{backups.place}</Mono>. Only what changed since 03:00 is sent.</> },
  { name: "Download", state: "waiting", usual: 25, summary: <>Pulls <Mono>{changing[0].service.image}:{changing[0].next}</Mono>, 214 MB, while {version.from} keeps running.</> },
  { name: "Replace", state: "waiting", usual: 15, offline: true, summary: <>Stops {version.from} and starts {version.to}, which updates its tables in both databases first.</> },
  { name: "Health check", state: "waiting", usual: 5, offline: true, summary: <>Visits go to {version.to} once <Mono>GET /api/health</Mono> answers 200.</> },
];
const sum = (of: typeof steps) => of.reduce((n, s) => n + s.usual, 0);
const online = sum(steps.filter((s) => !s.offline));
const offline = sum(steps.filter((s) => s.offline));

/**
 * A page rather than a dialog: it is read, linked and discussed, and once
 * started the same steps run here.
 */
export function AppUpdate() {
  const paths = usePaths();
  return (
    <Shell app={app} tab="Deployments">
      <PageHeader
        back={<BackLink to={`${paths.app("analytics")}/deployments`}>Deployments</BackLink>}
        title={`Update Plausible to ${version.to}`}
        facts={[`From ${version.from}`, `Takes about ${formatDuration(online + offline)}`, `Offline for about ${formatDuration(offline)}`]}
        actions={<Button variant="primary">Update Plausible</Button>}
      />
      <Columns
        main={
          <>
            <Card>
              <CardHeader title="What changes">
                {changing.length} of {updatePlan.length} images
              </CardHeader>
              <DataTable>
                <TableHead>
                  <HeaderCell>Service</HeaderCell>
                  <HeaderCell>Now</HeaderCell>
                  <HeaderCell>After</HeaderCell>
                  <HeaderCell>During the update</HeaderCell>
                </TableHead>
                <TableBody>
                  {plan.map(({ service: s, next }) => {
                    const changes = next !== s.tag;
                    return (
                      <Row key={s.name} className={changes ? undefined : "text-muted"}>
                        <Cell>
                          <RowTitle mono title={<span className={changes ? undefined : "font-normal"}>{s.name}</span>} meta={[<Mono key="i">{s.image}</Mono>]} />
                        </Cell>
                        <Cell className="text-muted">
                          <Mono>{s.tag}</Mono>
                        </Cell>
                        <Cell>{changes ? <Mono>{next}</Mono> : "Same image"}</Cell>
                        <Cell>{changes ? "Replaced" : "Keeps running"}</Cell>
                      </Row>
                    );
                  })}
                </TableBody>
              </DataTable>
              <CardFooter note="Your domain, environment variables and secrets stay as they are." />
            </Card>
            <Card>
              <CardHeader title="What happens" />
              <CardBody>
                <OfflineBar />
                <Timeline steps={steps} className="mt-6" />
              </CardBody>
            </Card>
          </>
        }
        side={
          <>
            <Card>
              <CardHeader title="Version 2.2.0">
                <span>
                  Released <Time date={released} now={now} />
                </span>
              </CardHeader>
              <CardBody className="flex flex-col items-start gap-3 text-ui">
                <p>Plausible's notes list what is new and anything you need to do by hand.</p>
                <Link href="https://github.com/plausible/analytics/releases" target="_blank" rel="noreferrer" className="inline-flex items-center gap-1">
                  Read the release notes
                  <ExternalIcon aria-hidden className="size-3.5 text-muted" />
                </Link>
              </CardBody>
            </Card>
            <Card>
              <CardHeader title="How to undo it" />
              <CardBody className="flex flex-col gap-4 text-ui">
                <Outcome title="If the update fails">
                  deploykit goes back to {version.from} and restores the backup by itself. You don't have to do anything.
                </Outcome>
                <Outcome title="If you change your mind">
                  Choose Undo update on this page within {backups.kept}. {version.from} and its data come back, and page views counted since the update are lost.
                </Outcome>
              </CardBody>
            </Card>
            <Card>
              <CardHeader title="Backup" />
              <KeyValueList
                className="px-5 py-2"
                items={[
                  ...copied.map((v) => ({ label: <Mono>{v.name}</Mono>, value: disk(v.sizeGB) })),
                  ...volumes.filter((v) => !v.backup).map((v) => ({ label: <Mono>{v.name}</Mono>, value: <span className="text-muted">Not included, logs only</span> })),
                  { label: "Stored in", value: backups.place, mono: true },
                  { label: "Kept until", value: <Time date={daysAgo(-14)} now={now} /> },
                ]}
              />
            </Card>
          </>
        }
      />
    </Shell>
  );
}

function Outcome({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div>
      <h3 className="font-medium">{title}</h3>
      <p className="mt-0.5 text-muted">{children}</p>
    </div>
  );
}

function OfflineBar() {
  const parts = [
    { label: `${version.from} online`, seconds: online, note: "Nothing changes for visitors", fill: "bg-data-quiet", text: "text-muted" },
    { label: "Offline", seconds: offline, note: "Page views are not counted", fill: "bg-fg", text: "font-medium text-fg" },
  ];
  return (
    <figure>
      <div className="flex gap-1">
        {parts.map((p) => (
          <div key={p.label} className="min-w-0" style={{ flex: `${p.seconds} 1 0` }}>
            <div aria-hidden className={cx("h-2 rounded-[2px]", p.fill)} />
            <p className={cx("mt-2 flex flex-wrap gap-x-2 text-ui", p.text)}>
              {p.label}
              <span className="font-normal text-muted tabular-nums">{formatDuration(p.seconds)}</span>
            </p>
            <p className="text-xs text-muted">{p.note}</p>
          </div>
        ))}
      </div>
    </figure>
  );
}
