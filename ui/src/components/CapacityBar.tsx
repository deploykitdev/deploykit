import { cx } from "./cx";

export function CapacityBar({ used, promised, label, threshold = 80, className }: { used: number; promised?: number; label: string; threshold?: number; className?: string }) {
  const width = (percent: number) => ({ width: `${Math.min(100, Math.max(0, percent))}%` });
  return (
    <div role="img" aria-label={label} className={cx("relative h-2 w-full overflow-hidden rounded-[2px] bg-control", className)}>
      {promised !== undefined && <span className="absolute inset-y-0 left-0 bg-data-quiet shadow-[2px_0_0_var(--surface)]" style={width(promised)} />}
      <span
        className={cx("absolute inset-y-0 left-0 transition-[width] duration-300 ease-in-out motion-reduce:transition-none", used >= threshold ? "bg-warning" : "bg-data")}
        style={width(used)}
      />
    </div>
  );
}
