import { cx } from "./cx";
import { StepIcon, stepTime, warningWord, type RunStep } from "./Pipeline";
import { StatusLabel } from "./StatusLabel";

export function Timeline({ steps, className }: { steps: RunStep[]; className?: string }) {
  return (
    <ol className={cx("flex flex-col", className)}>
      {steps.map((step, i) => {
        const quiet = step.state === "waiting" || step.state === "notrun";
        const time = stepTime(step);
        return (
          <li key={step.name} className="relative grid grid-cols-[16px_minmax(0,1fr)] gap-x-3 pb-5 last:pb-0">
            {i < steps.length - 1 && <span aria-hidden className="absolute top-6 bottom-1 left-[7.5px] w-px bg-line" />}
            <span className="flex h-5 items-center">
              <StepIcon state={step.state} />
            </span>
            <div className="min-w-0">
              <div className="flex min-h-5 flex-wrap items-center gap-x-3">
                <h3 className={cx("min-w-0 flex-1 truncate text-ui", quiet ? "text-muted" : "font-medium text-fg")}>{step.name}</h3>
                {step.state === "done" && step.warnings ? (
                  <StatusLabel kind="warning" size="sm">
                    {warningWord(step.warnings)}
                  </StatusLabel>
                ) : null}
                {time && <span className="shrink-0 text-xs text-muted tabular-nums">{time}</span>}
              </div>
              {step.summary && <p className={cx("mt-0.5 text-ui", step.state === "failed" ? "text-fg" : "text-muted")}>{step.summary}</p>}
              {step.detail && <div className="mt-2">{step.detail}</div>}
            </div>
          </li>
        );
      })}
    </ol>
  );
}
