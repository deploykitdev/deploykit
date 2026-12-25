import { useEffect, useId, useState } from "react";
import { cx } from "./cx";
import { OpenIcon } from "./icons";
import { LogLines, type LogLine } from "./LogLines";
import { StepIcon, stepTime, warningWord, type RunStep } from "./Pipeline";
import { StatusLabel } from "./StatusLabel";
import { t } from "../lang";

export type LogFoldStep = RunStep & {
  lines: LogLine[];
  /** All the step's lines, when lines holds only the latest. */
  lineCount?: number;
};

function opensItself(step: RunStep) {
  return step.state === "running" || step.state === "failed";
}

/**
 * defaultOpen names the steps open at first, instead of the running and
 * failed ones.
 */
export function LogFold({ steps, defaultOpen, className }: { steps: LogFoldStep[]; defaultOpen?: string[]; className?: string }) {
  const id = useId();
  const [open, setOpen] = useState(() => new Set(defaultOpen ?? steps.filter(opensItself).map((s) => s.name)));

  // Open each step as it starts running or fails, without closing any.
  const autoOpen = steps
    .filter(opensItself)
    .map((s) => s.name)
    .join("\n");
  useEffect(() => {
    if (!autoOpen) return;
    setOpen((prev) => {
      const names = autoOpen.split("\n").filter((n) => !prev.has(n));
      return names.length ? new Set([...prev, ...names]) : prev;
    });
  }, [autoOpen]);

  function toggle(name: string) {
    setOpen((prev) => {
      const next = new Set(prev);
      if (next.has(name)) next.delete(name);
      else next.add(name);
      return next;
    });
  }

  return (
    <div className={cx("overflow-hidden last:rounded-b-[7px]", className)}>
      {steps.map((step, i) => {
        const empty = step.lines.length === 0;
        const isOpen = !empty && open.has(step.name);
        const count = step.lineCount ?? step.lines.length;
        const quiet = step.state === "waiting" || step.state === "notrun";
        const panel = `${id}-${i}`;
        return (
          <div key={step.name} className="border-t border-line first:border-t-0">
            <h3>
              <button
                type="button"
                disabled={empty}
                aria-expanded={empty ? undefined : isOpen}
                aria-controls={isOpen ? panel : undefined}
                onClick={() => toggle(step.name)}
                className={cx(
                  "flex h-11 w-full items-center gap-2 px-5 text-left transition-colors duration-100 ease-out",
                  "enabled:hover:bg-row-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus",
                )}
              >
                <OpenIcon
                  aria-hidden
                  className={cx("size-3.5 shrink-0 transition-transform duration-100 ease-out", empty ? "text-subtle" : "text-muted", isOpen && "rotate-90")}
                />
                <StepIcon state={step.state} />
                <span className={cx("min-w-0 flex-1 truncate text-ui", quiet ? "text-muted" : "text-fg", opensItself(step) && "font-medium")}>
                  {step.name}
                </span>
                <span className="flex shrink-0 items-center gap-3 text-xs text-muted tabular-nums">
                  {count > 0 && <span>{t("{n, plural, one {# line} other {# lines}}", { n: count })}</span>}
                  {step.warnings ? (
                    <StatusLabel kind="warning" size="sm">
                      {warningWord(step.warnings)}
                    </StatusLabel>
                  ) : null}
                  <span>{stepTime(step)}</span>
                </span>
              </button>
            </h3>
            {isOpen && (
              <div id={panel}>
                <LogLines
                  lines={step.lines}
                  live={step.state === "running"}
                  follow={step.state === "running" || step.state === "failed"}
                  aria-label={t("{step}, log", { step: step.name })}
                  className="max-h-80 border-t border-line"
                />
              </div>
            )}
          </div>
        );
      })}
    </div>
  );
}
