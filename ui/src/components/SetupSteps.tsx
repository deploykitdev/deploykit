import type { ReactNode } from "react";
import { cx } from "./cx";
import { HealthyIcon } from "./icons";

export type SetupStep = {
  title: ReactNode;
  summary?: ReactNode;
  content?: ReactNode;
};

export function SetupSteps({ steps, current, className }: { steps: SetupStep[]; current: number; className?: string }) {
  return (
    <ol className={cx("flex flex-col", className)}>
      {steps.map((step, i) => {
        const state = i < current ? "done" : i === current ? "current" : "upcoming";
        return (
          <li
            key={i}
            aria-current={state === "current" ? "step" : undefined}
            className="relative grid grid-cols-[24px_minmax(0,1fr)] gap-x-3 pb-6 last:pb-0"
          >
            {i < steps.length - 1 && <span aria-hidden className="absolute top-7 bottom-1 left-[11.5px] w-px bg-line" />}
            <span
              className={cx(
                "flex size-6 items-center justify-center rounded-full border text-xs font-medium tabular-nums",
                state === "done" && "border-success-line bg-success-tint text-success",
                state === "current" && "border-fg text-fg",
                state === "upcoming" && "border-control text-muted",
              )}
            >
              {state === "done" ? <HealthyIcon aria-hidden className="size-3.5" /> : <span aria-hidden>{i + 1}</span>}
            </span>
            <div className="min-w-0 pt-0.5">
              <h3 className={cx("text-sm font-medium", state === "upcoming" ? "text-muted" : "text-fg")}>
                <span className="sr-only">
                  Step {i + 1}
                  {state === "done" ? ", done" : ""}:{" "}
                </span>
                {step.title}
              </h3>
              {step.summary && <p className="mt-0.5 text-ui text-muted">{step.summary}</p>}
              {state === "current" && step.content && <div className="mt-4">{step.content}</div>}
            </div>
          </li>
        );
      })}
    </ol>
  );
}
