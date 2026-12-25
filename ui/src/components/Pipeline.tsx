import type { ReactNode } from "react";
import { formatDuration } from "../format";
import { cx } from "./cx";
import { ErrorIcon, HealthyIcon, RunningIcon, WaitingIcon } from "./icons";
import { StatusLabel } from "./StatusLabel";
import { t } from "../lang";

export type StepState = "done" | "running" | "waiting" | "failed" | "notrun";

/**
 * seconds is how long it took, how long so far, or where it stopped; usual is
 * how long it usually takes, from past runs.
 */
export type RunStep = {
  name: string;
  state: StepState;
  seconds?: number;
  usual?: number;
  warnings?: number;
  summary?: ReactNode;
  detail?: ReactNode;
};

function stateWord(state: StepState) {
  switch (state) {
    case "done":
      return t("Done");
    case "running":
      return t("Running");
    case "waiting":
      return t("Waiting");
    case "failed":
      return t("Failed");
    case "notrun":
      return t("Not run");
  }
}

export function StepIcon({ state, className }: { state: StepState; className?: string }) {
  const icon = cx("size-4 shrink-0", className);
  return (
    <>
      {state === "done" && <HealthyIcon aria-hidden className={cx(icon, "text-success")} />}
      {state === "running" && <RunningIcon aria-hidden className={cx(icon, "animate-spin text-muted")} />}
      {state === "failed" && <ErrorIcon aria-hidden className={cx(icon, "text-error")} />}
      {(state === "waiting" || state === "notrun") && <WaitingIcon aria-hidden className={cx(icon, state === "waiting" ? "text-muted" : "text-subtle")} />}
      <span className="sr-only">{stateWord(state)}: </span>
    </>
  );
}

/**
 * stepTime writes a step's time the one way: 19s when done or stopped, "24s
 * so far, usually 58s" while running, "usually 58s" while waiting, and "Not
 * run" after a failure.
 */
export function stepTime({ state, seconds, usual }: Pick<RunStep, "state" | "seconds" | "usual">) {
  switch (state) {
    case "done":
    case "failed":
      return seconds === undefined ? "" : formatDuration(seconds);
    case "running": {
      const duration = formatDuration(seconds ?? 0);
      return usual ? t("{duration} so far, usually {usual}", { duration, usual: formatDuration(usual) }) : t("{duration} so far", { duration });
    }
    case "waiting":
      return usual ? t("usually {usual}", { usual: formatDuration(usual) }) : t("Waiting");
    case "notrun":
      return t("Not run");
  }
}

export function warningWord(n: number) {
  return t("{n, plural, one {# warning} other {# warnings}}", { n });
}

// How far a step's bar is filled, 0 to 100. A running step can't know its
// end, so it stops short of full until it is done.
function fill({ state, seconds = 0, usual }: RunStep) {
  if (state === "done") return 100;
  if (state === "running" || state === "failed") {
    if (!usual) return state === "failed" ? 100 : 50;
    return Math.min(state === "running" ? 95 : 100, Math.max(4, (seconds / usual) * 100));
  }
  return 0;
}

export function Pipeline({ steps, className }: { steps: RunStep[]; className?: string }) {
  return (
    <ol className={cx("flex gap-1", className)}>
      {steps.map((step) => {
        const quiet = step.state === "waiting" || step.state === "notrun";
        const pct = fill(step);
        return (
          <li key={step.name} className="min-w-0 flex-1">
            <div className="flex h-5 items-center gap-1.5 pr-2">
              <StepIcon state={step.state} />
              <span
                className={cx(
                  "truncate text-ui",
                  quiet ? "text-muted" : "text-fg",
                  (step.state === "running" || step.state === "failed") && "font-medium",
                )}
              >
                {step.name}
              </span>
            </div>
            <div aria-hidden className="mt-2 h-1 overflow-hidden rounded-full bg-control">
              {pct > 0 && (
                <div
                  className={cx("h-full rounded-full transition-[width] duration-300 ease-in-out", step.state === "failed" ? "bg-error" : "bg-data")}
                  style={{ width: `${pct}%` }}
                />
              )}
            </div>
            <div className="mt-2 flex min-h-4 flex-wrap items-center gap-x-2 pr-2 text-xs text-muted tabular-nums">
              <span>{stepTime(step)}</span>
              {step.state === "done" && step.warnings ? (
                <StatusLabel kind="warning" size="sm">
                  {warningWord(step.warnings)}
                </StatusLabel>
              ) : null}
            </div>
          </li>
        );
      })}
    </ol>
  );
}
