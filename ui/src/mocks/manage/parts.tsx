import { Tooltip as BaseTooltip } from "@base-ui/react/tooltip";
import { useRef, useState, type KeyboardEvent, type PointerEvent } from "react";
import { Button } from "../../components/Button";
import { Card, CardFooter, CardHeader } from "../../components/Card";
import { cx } from "../../components/cx";
import { Cell, DataTable, HeaderCell, Row, RowTitle, TableBody, TableHead } from "../../components/DataTable";
import { floatingSurface } from "../../components/floating";
import { KeyValueList, type KeyValue } from "../../components/KeyValueList";
import { Sparkline } from "../../components/Sparkline";
import { StatRow } from "../../components/Stat";
import { StatusLabel, type StatusKind } from "../../components/StatusLabel";
import { Time } from "../../components/Time";
import { now, type App, type Role, type Service, type ServiceState } from "../data";
import { backups, disk, diskGB, memory, split, total, type ListedService } from "./fixtures";
import { formatDuration, formatWhen } from "../../format";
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

const marks: Record<"public" | "internal" | "database", string> = {
  public: "bg-fg",
  internal: "bg-data-2",
  database: "border-[1.5px] border-muted",
};
const markOf = (role: Role) => (role === "web" ? "public" : role === "database" ? "database" : "internal");
const markOrder = ["public", "internal", "database"];

const roleWords: Record<Role, string> = {
  web: "Web",
  worker: "Worker",
  database: "Database",
  cache: "Cache",
  storage: "Storage",
  internal: "Internal",
};

const markClass = (s: ListedService) => cx("size-2 shrink-0 rounded-[2px]", s.state === "running" ? marks[markOf(s.role)] : "bg-error");
const byMark = (services: ListedService[]) => [...services].sort((a, b) => markOrder.indexOf(markOf(a.role)) - markOrder.indexOf(markOf(b.role)));

export function ServiceMarks({ services, named }: { services: ListedService[]; named?: boolean }) {
  const sorted = byMark(services);
  const [active, setActive] = useState<number | null>(null);
  const squares = useRef<(HTMLSpanElement | null)[]>([]);
  const marksRow = (
    <span aria-hidden className="inline-flex shrink-0 items-center gap-0.5">
      {sorted.map((s, i) => (
        <span
          key={i}
          ref={(el) => {
            squares.current[i] = el;
          }}
          className={cx(markClass(s), "transition-[box-shadow] duration-100 ease-out", i === active && "shadow-[0_0_0_1px_var(--surface),0_0_0_2px_var(--fg)]")}
        />
      ))}
    </span>
  );
  if (!named) return marksRow;

  // Squares are 8px with a 2px gap, so the pointer picks the one under it or
  // the nearest, and the gaps never drop the tooltip.
  const at = (e: PointerEvent<HTMLElement>) => {
    const i = Math.floor((e.clientX - e.currentTarget.getBoundingClientRect().left) / 10);
    return Math.max(0, Math.min(sorted.length - 1, i));
  };
  const onKeyDown = (e: KeyboardEvent<HTMLElement>) => {
    const step = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
    if (e.key === "Escape") setActive(null);
    else if (e.key === "Home") setActive(0);
    else if (e.key === "End") setActive(sorted.length - 1);
    else if (step) setActive((a) => Math.max(0, Math.min(sorted.length - 1, (a ?? -1) + step)));
    else return;
    e.preventDefault();
  };
  const current = active !== null ? sorted[active] : undefined;
  const down = services.filter((s) => s.state !== "running").length;
  return (
    <>
      <span
        role="group"
        tabIndex={0}
        aria-label={`${services.length} ${services.length === 1 ? "service" : "services"}${down ? `, ${down} not running` : ""}`}
        onPointerMove={(e) => setActive(at(e))}
        onPointerDown={(e) => setActive(at(e))}
        onPointerLeave={() => setActive(null)}
        onKeyDown={onKeyDown}
        onFocus={(e) => {
          if (e.currentTarget.matches(":focus-visible") && active === null) setActive(0);
        }}
        onBlur={() => setActive(null)}
        className="focus-ring -my-2 inline-flex rounded py-2 select-none"
      >
        {marksRow}
      </span>
      <BaseTooltip.Root open={current !== undefined}>
        <BaseTooltip.Portal>
          <BaseTooltip.Positioner anchor={active !== null ? squares.current[active] : null} side="top" sideOffset={8} className="pointer-events-none z-50">
            <BaseTooltip.Popup aria-hidden className={cx(floatingSurface, "rounded-md")}>
              {current && <ServiceTip service={current} usedBy={sorted.filter((o) => o.dependsOn?.includes(current.name)).map((o) => o.name)} />}
            </BaseTooltip.Popup>
          </BaseTooltip.Positioner>
        </BaseTooltip.Portal>
      </BaseTooltip.Root>
      <span className="sr-only" aria-live="polite">
        {current ? `${current.name}: ${current.state === "running" ? roleWords[current.role] : states[current.state][1]}` : ""}
      </span>
    </>
  );
}

// It keeps one width, so moving along the marks swaps its content and nothing
// jumps.
function ServiceTip({ service: s, usedBy }: { service: ListedService; usedBy: string[] }) {
  const running = s.state === "running";
  const dataGB = s.volumes?.reduce((sum, v) => sum + v.sizeGB, 0);
  const stats: { value: string; label: string; of?: number }[] = [];
  if (!running && s.restarts) stats.push({ value: String(s.restarts), label: "restarts, 24h" });
  if (s.memoryMB !== undefined) stats.push({ value: memory(s.memoryMB), label: s.memoryLimitMB ? `of ${memory(s.memoryLimitMB)}` : "memory", of: s.memoryLimitMB && (s.memoryMB / s.memoryLimitMB) * 100 });
  if (s.cpu !== undefined) stats.push({ value: `${s.cpu}%`, label: "CPU" });
  if (dataGB) stats.push({ value: disk(dataGB), label: "data" });
  if (running && s.started) stats.push({ value: formatDuration((now.getTime() - s.started.getTime()) / 1000), label: "up" });
  const shown = usedBy.slice(0, 3);
  const more = usedBy.length - shown.length;
  return (
    <div className="w-72 text-xs">
      <div className="px-3 py-2.5">
        <div className="flex items-center gap-2">
          <span aria-hidden className={markClass(s)} />
          <span className="min-w-0 flex-1 truncate font-mono text-ui font-medium text-fg">{s.name}</span>
          <span className="pl-3">{stateLabel(s.state, "sm")}</span>
        </div>
        <p className="flex gap-x-3 pl-4 text-muted">
          {s.domain ? (
            <span className="truncate font-mono text-fg">{s.domain}</span>
          ) : (
            <>
              <span>{roleWords[s.role]}</span>
              {s.port && <span className="font-mono">:{s.port}</span>}
            </>
          )}
        </p>
        {!running && s.started ? <p className="mt-1 pl-4 text-fg">Last restart at {formatWhen(s.started, now)}</p> : null}
        {shown.length > 0 && (
          <p className="mt-1 truncate pl-4 text-muted">
            {"Used by "}
            {shown.map((name, i) => (
              <span key={name}>
                {i > 0 && ", "}
                <span className="font-mono text-fg">{name}</span>
              </span>
            ))}
            {more > 0 && ` +${more}`}
          </p>
        )}
      </div>
      {stats.length > 0 && (
        <div className="grid gap-3 border-t border-float-line py-2.5 pr-3 pl-7" style={{ gridTemplateColumns: `repeat(${stats.length}, minmax(0, 1fr))` }}>
          {stats.map((st) => (
            <div key={st.label} className="min-w-0">
              <p className="truncate text-ui font-medium tabular-nums text-fg">{st.value}</p>
              {st.of !== undefined && (
                <span aria-hidden className="mt-1 block h-1 overflow-hidden rounded-full bg-float-control">
                  <span className={cx("block h-full rounded-full", st.of >= 80 ? "bg-warning" : "bg-data")} style={{ width: `${Math.min(100, st.of)}%` }} />
                </span>
              )}
              <p className="mt-0.5 truncate text-muted">{st.label}</p>
            </div>
          ))}
        </div>
      )}
      {s.image && (
        <p className="truncate rounded-b-md border-t border-float-line bg-float-footer py-2 pr-3 pl-7 font-mono text-muted">
          {s.image}:{s.tag}
        </p>
      )}
    </div>
  );
}

export function MarkLegend() {
  return (
    <span className="flex items-center gap-4 text-xs text-muted">
      {[
        [marks.public, "Has a domain"],
        [marks.internal, "Internal"],
        [marks.database, "Database"],
        ["bg-error", "Unhealthy"],
      ].map(([mark, label]) => (
        <span key={label} className="flex items-center gap-1.5">
          <span aria-hidden className={cx("size-2 rounded-[2px]", mark)} />
          {label}
        </span>
      ))}
    </span>
  );
}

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
