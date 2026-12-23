import type { ReactNode } from "react";
import { cx } from "./cx";
import { RunningIcon } from "./icons";

// live makes the label a live region; the detail stays out of it, so a
// running timer isn't re-read every second.
function Caption({ label, detail, icon, live }: { label: ReactNode; detail?: ReactNode; icon?: ReactNode; live?: boolean }) {
  return (
    <div className="flex items-center gap-1.5 text-ui">
      {icon}
      <span role={live ? "status" : undefined} className="min-w-0 flex-1 truncate">
        {label}
      </span>
      {detail && <span className="shrink-0 text-muted tabular-nums">{detail}</span>}
    </div>
  );
}

/**
 * With a value it is a bar, for many known steps; without one it is a spinner
 * beside the current step, for work whose length is unknown.
 */
export function Progress({ value, label, detail, className }: { value?: number; label: ReactNode; detail?: ReactNode; className?: string }) {
  if (value === undefined) {
    return (
      <div aria-busy className={className}>
        <Caption live label={label} detail={detail} icon={<RunningIcon className="size-4 shrink-0 animate-spin text-muted" aria-hidden />} />
      </div>
    );
  }
  const pct = Math.min(100, Math.max(0, value));
  return (
    <div className={cx("flex flex-col gap-1.5", className)}>
      <Caption label={label} detail={detail} />
      <div
        role="progressbar"
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={Math.round(pct)}
        aria-label={typeof label === "string" ? label : undefined}
        className="h-1 overflow-hidden rounded-full bg-control"
      >
        <div className="h-full rounded-full bg-data transition-[width] duration-300 ease-in-out" style={{ width: `${pct}%` }} />
      </div>
    </div>
  );
}

export function SegmentedProgress({
  steps,
  current,
  currentValue = 50,
  failed,
  label,
  detail,
  className,
}: {
  steps: string[];
  /** Index of the step under way; steps.length when all are done. */
  current: number;
  /** How far the current step is, 0 to 100. */
  currentValue?: number;
  failed?: boolean;
  label?: ReactNode;
  detail?: ReactNode;
  className?: string;
}) {
  const done = current >= steps.length;
  const valueText = done ? `All ${steps.length} steps done` : `Step ${current + 1} of ${steps.length}: ${steps[current]}${failed ? ", failed" : ""}`;
  return (
    <div className={cx("flex flex-col gap-1.5", className)}>
      {label && <Caption label={label} detail={detail} />}
      <div
        role="progressbar"
        aria-valuemin={0}
        aria-valuemax={steps.length}
        aria-valuenow={Math.min(current, steps.length)}
        aria-valuetext={valueText}
        aria-label={typeof label === "string" ? label : "Progress"}
        className="flex gap-1"
      >
        {steps.map((step, i) => (
          <div key={step} className="h-1 flex-1 overflow-hidden rounded-full bg-control">
            {i < current && <div className="h-full w-full rounded-full bg-data" />}
            {i === current && (
              <div
                className={cx("h-full rounded-full transition-[width] duration-300 ease-in-out", failed ? "bg-error" : "bg-data")}
                style={{ width: `${Math.min(100, Math.max(0, currentValue))}%` }}
              />
            )}
          </div>
        ))}
      </div>
    </div>
  );
}
