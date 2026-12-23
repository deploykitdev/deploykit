import type { ReactNode } from "react";
import { cx } from "./cx";
import { StepIcon, type StepState } from "./Pipeline";

export type Service = { name: string; version?: string; state: StepState };

/**
 * Pass a LogLines as children and it joins the strip's bottom edge.
 */
export function ServiceStrip({ services, children, className }: { services: Service[]; children?: ReactNode; className?: string }) {
  // Empty cells finish the last row, so the dividers stay a grid.
  const fillers = (4 - (services.length % 4)) % 4;
  return (
    <div className={cx("overflow-hidden rounded-md border border-line", className)}>
      <ul className="grid grid-cols-2 gap-px bg-line sm:grid-cols-4">
        {services.map((s) => {
          const quiet = s.state === "waiting" || s.state === "notrun";
          return (
            <li key={s.name} className="flex h-10 min-w-0 items-center gap-2 bg-surface px-3">
              <StepIcon state={s.state} />
              <span className={cx("truncate font-mono text-ui", quiet ? "text-muted" : "text-fg")}>{s.name}</span>
              {s.version && <span className="shrink-0 font-mono text-xs text-muted">{s.version}</span>}
            </li>
          );
        })}
        {Array.from({ length: fillers }, (_, i) => (
          <li key={`filler-${i}`} aria-hidden className={cx("bg-surface", i >= services.length % 2 && "hidden sm:block")} />
        ))}
      </ul>
      {children && <div className="border-t border-line">{children}</div>}
    </div>
  );
}
