import { useEffect, useState, type ReactNode } from "react";
import { AppLogo } from "../../components/AppLogo";
import { Card, CardHeader } from "../../components/Card";
import { cx } from "../../components/cx";
import { Cell, DataTable, foldCell, foldTitle, HeaderCell, Row, RowTitle, TableBody, TableHead } from "../../components/DataTable";
import { HealthyIcon, InfoIcon, SSHKeyIcon } from "../../components/icons";
import { Link } from "../../components/Link";
import { LinkRow } from "../../components/LinkRow";
import { MockedBadge } from "../../components/Mocked";
import { StatusLabel } from "../../components/StatusLabel";
import { Time } from "../../components/Time";
import { now } from "../data";
import { memory } from "../manage/fixtures";
import { Mono } from "../manage/shell";
import { usePaths } from "../routes";
import { cpuOf, hostedApps, READING_EVERY_MS, READINGS, type HostedApp } from "./data";

export function useMockedReading(live: boolean) {
  const [reading, setReading] = useState(READINGS);
  useEffect(() => {
    if (!live) return;
    const timer = setInterval(() => setReading((n) => n + 1), READING_EVERY_MS);
    return () => clearInterval(timer);
  }, [live]);
  return reading;
}

function MockedHeader({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <CardHeader
      title={
        <span className="flex items-center gap-2">
          {title}
          <MockedBadge />
        </span>
      }
    >
      {children}
    </CardHeader>
  );
}

const percent = (part: number, whole: number) => (part / whole) * 100;

function MemoryOfLimit({ app }: { app: HostedApp }) {
  const share = percent(app.memoryMB, app.limitMB);
  return (
    <div className="w-32">
      <p className="whitespace-nowrap tabular-nums">
        {memory(app.memoryMB)} <span className="text-muted">of {memory(app.limitMB)}</span>
      </p>
      <span aria-hidden className="mt-1.5 block h-1 overflow-hidden rounded-full bg-control">
        <span className={cx("block h-full rounded-full", share >= 80 ? "bg-warning" : "bg-data")} style={{ width: `${share}%` }} />
      </span>
    </div>
  );
}

export function MockedApps({ reading, live }: { reading: number; live: boolean }) {
  const paths = usePaths();
  return (
    <Card>
      <MockedHeader title="Apps">{live ? `${hostedApps.length} apps, all healthy` : `${hostedApps.length} apps, as last seen`}</MockedHeader>
      <DataTable className="sm:min-w-[720px] sm:table-fixed">
        <TableHead>
          <HeaderCell className="sm:w-[242px]">App</HeaderCell>
          <HeaderCell className={cx(foldCell, "sm:w-[98px]")}>Status</HeaderCell>
          <HeaderCell className={foldCell}>Running</HeaderCell>
          <HeaderCell align="right" className="max-sm:pr-4 sm:w-[60px]">
            CPU
          </HeaderCell>
          <HeaderCell className={cx(foldCell, "sm:w-[172px] sm:pl-6")}>Memory</HeaderCell>
        </TableHead>
        <TableBody>
          {hostedApps.map((app) => (
            <Row key={app.slug} rich>
              <Cell className={foldTitle}>
                <div className="flex items-center gap-3">
                  <AppLogo name={app.name} template={app.template} />
                  <RowTitle
                    title={<Link to={paths.app(app.slug)}>{app.name}</Link>}
                    meta={[<Mono key="domain">{app.domain}</Mono>]}
                    folded={["Healthy", <Mono key="domain">{app.domain}</Mono>]}
                  />
                </div>
              </Cell>
              <Cell className={foldCell}>
                <StatusLabel kind="healthy">Healthy</StatusLabel>
              </Cell>
              <Cell className={foldCell}>
                <p className="flex min-w-0 gap-2">
                  <Mono>{app.version}</Mono>
                  <span className="truncate text-muted">{app.change}</span>
                </p>
                <p className="mt-0.5 truncate text-xs text-muted">
                  <Time date={app.deployed} now={now} /> by {app.by}
                </p>
              </Cell>
              <Cell align="right" className="max-sm:pr-4">
                {cpuOf(app, reading).toFixed(1)}%
              </Cell>
              <Cell className={cx(foldCell, "sm:pl-6")}>
                <MemoryOfLimit app={app} />
              </Cell>
            </Row>
          ))}
        </TableBody>
      </DataTable>
    </Card>
  );
}

const upkept = ["Security fixes install by themselves", "Only ports 22, 80 and 443 are open"];

export function MockedUpkeep({ live }: { live: boolean }) {
  return (
    <Card>
      <MockedHeader title="Upkeep">{live ? "Nothing needs you" : "As last seen"}</MockedHeader>
      <LinkRow icon={InfoIcon} to="#" className="rounded-none!">
        2 other updates can wait
      </LinkRow>
      <LinkRow icon={SSHKeyIcon} to="#">
        1 other SSH key can log in
      </LinkRow>
      <ul>
        {upkept.map((fact) => (
          <li key={fact} className="flex h-11 items-center gap-3 border-t border-line px-5 text-ui text-muted">
            <HealthyIcon aria-hidden className="size-4 shrink-0 text-success" />
            {fact}
          </li>
        ))}
      </ul>
    </Card>
  );
}
