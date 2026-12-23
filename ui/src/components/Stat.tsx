import type { ReactNode } from "react";
import { cx } from "./cx";
import type { Icon } from "./icons";

export type StatComparison = {
  text: ReactNode;
  icon?: Icon;
  status?: "warning" | "error";
};

export function Metric({ value, unit }: { value: ReactNode; unit?: ReactNode }) {
  return (
    <span className="text-2xl/7 font-semibold tabular-nums tracking-[-0.015em]">
      {value}
      {unit && <span className="ml-0.5 text-ui font-medium tracking-normal text-muted">{unit}</span>}
    </span>
  );
}

/**
 * A chart, if any, goes in children, under the period.
 */
export function Stat({
  label,
  value,
  unit,
  comparison,
  period,
  fix,
  className,
  children,
}: {
  label: ReactNode;
  value: ReactNode;
  unit?: ReactNode;
  comparison?: StatComparison;
  period?: ReactNode;
  fix?: ReactNode;
  className?: string;
  children?: ReactNode;
}) {
  const ComparisonIcon = comparison?.icon;
  return (
    <div className={cx("flex flex-col p-5", className)}>
      <div className="flex items-center justify-between gap-3">
        <p className="min-w-0 truncate text-ui text-muted">{label}</p>
        {fix && <span className="shrink-0 whitespace-nowrap">{fix}</span>}
      </div>
      <p className="mt-1 flex flex-wrap items-baseline gap-x-2">
        <Metric value={value} unit={unit} />
        {comparison && (
          <span className="text-ui text-muted">
            {ComparisonIcon && (
              <ComparisonIcon
                className={cx(
                  "mr-1 inline-block size-4 align-[-3px]",
                  comparison.status === "warning" ? "text-warning" : comparison.status === "error" ? "text-error" : "text-muted",
                )}
                aria-hidden
              />
            )}
            {comparison.text}
          </span>
        )}
      </p>
      {period && <p className="mt-1 text-xs text-muted">{period}</p>}
      {children && <div className="mt-4">{children}</div>}
    </div>
  );
}

export function StatRow({ label, value, unit, chart, className }: { label: ReactNode; value: ReactNode; unit?: ReactNode; chart?: ReactNode; className?: string }) {
  return (
    <div className={cx("flex h-16 items-center gap-3 border-b border-line px-5 last:border-b-0", className)}>
      <div className="min-w-0 flex-1">
        <p className="truncate text-ui text-muted">{label}</p>
        <p>
          <Metric value={value} unit={unit} />
        </p>
      </div>
      {chart && <div className="flex w-[148px] shrink-0 justify-end">{chart}</div>}
    </div>
  );
}
