import type { ReactNode } from "react";
import { Link as RouterLink } from "react-router";
import { cx } from "./cx";
import { Meter } from "./Meter";
import { StatusLabel, type StatusKind } from "./StatusLabel";

export type ServerMetrics = { cpu: number; memory: number; disk: number };

type MeterRowProps = {
  name: string;
  status: { kind: StatusKind; label: ReactNode };
  place: ReactNode[];
  /** Percent used, or null when there are no metrics (unreachable, just added). */
  metrics: ServerMetrics | null;
  to?: string;
  threshold?: number;
  className?: string;
};

const meters = [
  { key: "cpu", label: "CPU" },
  { key: "memory", label: "Memory" },
  { key: "disk", label: "Disk" },
] as const;

export function MeterRow({ name, status, place, metrics, to, threshold, className }: MeterRowProps) {
  const content = (
    <>
      <p className="col-start-1 row-start-1 flex min-w-0 items-center gap-3">
        <span className="truncate font-mono text-sm font-medium">{name}</span>
        <StatusLabel kind={status.kind}>
          {status.label}
        </StatusLabel>
      </p>
      {meters.map((m) => (
        <span key={m.key} aria-hidden className="row-start-1 text-xs text-muted">
          {m.label}
        </span>
      ))}
      <p className="col-start-1 row-start-2 flex min-w-0 gap-3 self-start truncate text-xs leading-5 text-muted">
        {place.map((fact, i) => (
          <span key={i} className="shrink-0 last:shrink last:truncate">
            {fact}
          </span>
        ))}
      </p>
      {meters.map((m) => (
        <Meter key={m.key} size="row" label={m.label} value={metrics ? metrics[m.key] : null} threshold={threshold} className="row-start-2" />
      ))}
    </>
  );
  const rowClass = cx(
    "grid h-20 grid-cols-[minmax(0,1fr)_80px_80px_80px] content-center gap-x-6 gap-y-1 border-line px-5 [&+&]:border-t",
    to &&
      "transition-colors duration-100 ease-out first:rounded-t-[7px] last:rounded-b-[7px] hover:bg-row-hover focus-visible:rounded-md focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus",
    className,
  );
  if (to !== undefined) {
    return (
      <RouterLink to={to} className={rowClass}>
        {content}
      </RouterLink>
    );
  }
  return <div className={rowClass}>{content}</div>;
}
