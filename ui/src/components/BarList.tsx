import { cx } from "./cx";

export type BarListItem = {
  label: string;
  method?: string;
  value: number;
};

export function BarList({
  items,
  format = (v) => v.toLocaleString("en-GB"),
  label,
  className,
}: {
  items: BarListItem[];
  format?: (value: number) => string;
  label: string;
  className?: string;
}) {
  const rows = [...items].sort((a, b) => b.value - a.value).slice(0, 5);
  const max = Math.max(0, ...rows.map((r) => r.value));
  const hasMethod = rows.some((r) => r.method);
  return (
    <ol aria-label={label} className={cx("flex flex-col", className)}>
      {rows.map((row, i) => (
        <li key={i} className="flex h-12 flex-col justify-center px-5">
          <div className="flex h-5 items-center gap-3">
            {hasMethod && <span className="w-10 shrink-0 font-mono text-xs text-muted">{row.method}</span>}
            <span className="min-w-0 flex-1 truncate font-mono text-xs text-fg">{row.label}</span>
            <span className="shrink-0 text-ui tabular-nums">{format(row.value)}</span>
          </div>
          <div className="mt-1.5 h-1 overflow-hidden rounded-full bg-control" aria-hidden>
            <div
              className="h-full rounded-full bg-data transition-[width] duration-300 ease-in-out"
              style={{ width: max > 0 ? `${(row.value / max) * 100}%` : 0 }}
            />
          </div>
        </li>
      ))}
    </ol>
  );
}
