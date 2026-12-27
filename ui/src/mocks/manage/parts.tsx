import { Button } from "../../components/Button";
import { Card, CardFooter, CardHeader } from "../../components/Card";
import { Cell, DataTable, HeaderCell, Row, RowTitle, TableBody, TableHead } from "../../components/DataTable";
import { KeyValueList, type KeyValue } from "../../components/KeyValueList";
import { Sparkline } from "../../components/Sparkline";
import { StatRow } from "../../components/Stat";
import { StatusLabel, type StatusKind } from "../../components/StatusLabel";
import { Time } from "../../components/Time";
import { now, type App, type Service, type ServiceState } from "../data";
import { backups, disk, diskGB, memory, split, total } from "./fixtures";
import { formatWhen } from "../../format";
import { Mono } from "./shell";

const states: Record<ServiceState, [StatusKind, string]> = {
  running: ["healthy", "Running"],
  starting: ["running", "Starting"],
  unhealthy: ["error", "Unhealthy"],
  restarting: ["running", "Restarting"],
  stopped: ["stopped", "Stopped"],
};
const stateLabel = (state: ServiceState, size?: "sm") => <StatusLabel kind={states[state][0]} size={size}>{states[state][1]}</StatusLabel>;
export const serviceStatus = (s: Service) => stateLabel(s.state);

export function DataCard({ title = "Data", services }: { title?: string; services: Service[] }) {
  const volumes = services.flatMap((s) => (s.volumes ?? []).map((v) => ({ ...v, service: s.name }))).sort((a, b) => b.sizeGB - a.sizeGB);
  const named = services.length > 1;
  const last = volumes.find((v) => v.backup)?.backup;
  return (
    <Card>
      <CardHeader title={title}>
        {last && (
          <StatusLabel kind="healthy">
            <span>
              Backed up <Time date={last} now={now} />
            </span>
          </StatusLabel>
        )}
      </CardHeader>
      <DataTable>
        <TableHead>
          <HeaderCell>Volume</HeaderCell>
          {named && <HeaderCell>Service</HeaderCell>}
          <HeaderCell>Last backup</HeaderCell>
          <HeaderCell align="right">Size</HeaderCell>
        </TableHead>
        <TableBody>
          {volumes.map((v) => (
            <Row key={v.name}>
              <Cell>
                <RowTitle mono title={v.name} meta={[<Mono key="m">{v.mount}</Mono>]} />
              </Cell>
              {named && (
                <Cell>
                  <Mono>{v.service}</Mono>
                </Cell>
              )}
              <Cell>{v.backup ? <Time date={v.backup} now={now} /> : <span className="text-muted">Not backed up, logs only</span>}</Cell>
              <Cell align="right">{disk(v.sizeGB)}</Cell>
            </Row>
          ))}
        </TableBody>
      </DataTable>
      <CardFooter
        note={
          <>
            {backups.every}, kept for {backups.kept} in <Mono>{backups.place}</Mono>.
          </>
        }
      >
        <Button>Back up now</Button>
      </CardFooter>
    </Card>
  );
}

const DAY_MS = 86_400_000;

function lastDay(trend: number[], latest: number, format: (value: number) => string) {
  const end = trend.length - 1;
  return {
    data: trend.map((v) => (v / trend[end]) * latest),
    titles: trend.map((_, i) => formatWhen(new Date(now.getTime() - ((end - i) / end) * DAY_MS), now)),
    format,
  };
}

const ofOneCore = (cpu: number) => `${Number(cpu.toFixed(1))}%`;

export function ResourcesCard({ app, trends }: { app: App; trends: { memory: number[]; cpu: number[]; disk: number[] } }) {
  const memoryMB = total(app, (s) => s.memoryMB);
  const cpu = total(app, (s) => s.cpu);
  const data = total(app, diskGB);
  const [used, unit] = split(memory(memoryMB));
  const [size, sizeUnit] = split(disk(data));
  return (
    <Card>
      <CardHeader title="Resources">Last 24 hours</CardHeader>
      <StatRow label="Memory" value={used} unit={unit} chart={<Sparkline label="Memory over the last 24 hours" {...lastDay(trends.memory, memoryMB, memory)} />} />
      <StatRow label="CPU, of one core" value={ofOneCore(cpu)} chart={<Sparkline label="CPU over the last 24 hours" {...lastDay(trends.cpu, cpu, ofOneCore)} />} />
      <StatRow label="Data on disk" value={size} unit={sizeUnit} chart={<Sparkline label="Data on disk over the last 24 hours" {...lastDay(trends.disk, data, disk)} />} />
    </Card>
  );
}

export function DetailsCard({ items }: { items: KeyValue[] }) {
  return (
    <Card>
      <CardHeader title="Details" />
      <KeyValueList items={items} className="px-5 py-2" />
    </Card>
  );
}
