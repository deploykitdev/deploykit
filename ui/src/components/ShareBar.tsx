import { cx } from "./cx";

export type SharePart = {
  label: string;
  value: number;
  tone?: "data" | "data-2" | "quiet" | "warning" | "error";
};

const tones: Record<NonNullable<SharePart["tone"]>, string> = {
  data: "bg-data",
  "data-2": "bg-data-2",
  quiet: "bg-data-quiet",
  warning: "bg-warning",
  error: "bg-error",
};

const percent = new Intl.NumberFormat("en-GB", { maximumFractionDigits: 1, minimumFractionDigits: 1 });

/**
 * A part is never drawn thinner than 4px, so a small problem stays visible.
 */
export function ShareBar({ parts, label, className }: { parts: SharePart[]; label: string; className?: string }) {
  const total = parts.reduce((sum, p) => sum + p.value, 0);
  const share = (v: number) => (total > 0 ? (v / total) * 100 : 0);
  return (
    <figure className={cx("flex flex-col gap-3", className)}>
      <div className="flex h-2 gap-0.5 overflow-hidden rounded-[2px]" aria-hidden>
        {total === 0 ? (
          <div className="flex-1 bg-control" />
        ) : (
          parts
            .filter((p) => p.value > 0)
            .map((p) => (
              <div
                key={p.label}
                className={cx("min-w-1 transition-[flex-grow] duration-300 ease-in-out", tones[p.tone ?? "data"])}
                style={{ flexGrow: p.value, flexBasis: 0 }}
              />
            ))
        )}
      </div>
      <figcaption className="sr-only">{label}</figcaption>
      <ul className="flex flex-wrap gap-x-5 gap-y-1 text-ui">
        {parts.map((p) => (
          <li key={p.label} className="flex items-center gap-1.5">
            <span aria-hidden className={cx("size-2 shrink-0 rounded-sm", tones[p.tone ?? "data"])} />
            <span className="text-muted">{p.label}</span>
            <span className="tabular-nums text-fg">{percent.format(share(p.value))}%</span>
          </li>
        ))}
      </ul>
    </figure>
  );
}
