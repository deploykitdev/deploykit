import { cx } from "./cx";

export function Meter({
  value,
  label,
  size = "table",
  threshold = 80,
  className,
}: {
  /** Percent used, 0 to 100, or null when there are no metrics. */
  value: number | null;
  label: string;
  size?: "table" | "row";
  threshold?: number;
  className?: string;
}) {
  const width = size === "table" ? "w-[72px]" : "w-20";
  if (value === null) {
    return (
      <div className={cx("flex flex-col gap-1.5", width, className)} role="meter" aria-label={label} aria-valuetext="No metrics">
        <span className="text-ui text-muted" aria-hidden>
          —
        </span>
        <span className="h-1 rounded-full bg-control" aria-hidden />
      </div>
    );
  }
  const pct = Math.min(100, Math.max(0, value));
  const over = pct >= threshold;
  return (
    <div
      className={cx("flex flex-col gap-1.5", width, className)}
      role="meter"
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(pct)}
      aria-valuetext={`${Math.round(pct)}%`}
    >
      <span className="text-ui tabular-nums" aria-hidden>
        {Math.round(pct)}%
      </span>
      <span className="h-1 overflow-hidden rounded-full bg-control" aria-hidden>
        <span
          className={cx("block h-full rounded-full transition-[width] duration-300 ease-in-out", over ? "bg-warning" : "bg-data")}
          style={{ width: `${pct}%` }}
        />
      </span>
    </div>
  );
}
