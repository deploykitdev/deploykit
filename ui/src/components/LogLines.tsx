import { useLayoutEffect, useRef } from "react";
import { formatClock } from "../format";
import { cx } from "./cx";

/**
 * out is plain output in --fg; dim is what the tool prints dim (progress, file
 * paths); command is a `$` line; status is deploykit's own line; warning is
 * what the tool printed yellow; error what it printed red. Every other colour
 * is out.
 */
export type LogTone = "out" | "dim" | "command" | "status" | "warning" | "error";

export type LogLine = { text: string; tone?: LogTone; time?: Date };

const tones: Record<LogTone, string> = {
  out: "text-fg",
  dim: "text-muted",
  command: "text-muted",
  status: "text-muted",
  warning: "text-warning-fg",
  error: "bg-error-tint text-error-fg",
};

/**
 * live follows new lines while the reader is at the bottom and ends with the
 * cursor; follow alone starts at the end without the cursor, for a failed step.
 * It has no border or corners of its own, so it can join the edge of a card or
 * a ServiceStrip; cap its height with className (max-h-80) to make it scroll.
 */
export function LogLines({
  lines,
  live,
  follow = live,
  className,
  "aria-label": label,
}: {
  lines: LogLine[];
  live?: boolean;
  follow?: boolean;
  className?: string;
  "aria-label"?: string;
}) {
  const box = useRef<HTMLDivElement>(null);
  const atBottom = useRef(true);

  useLayoutEffect(() => {
    const el = box.current;
    if (follow && el && atBottom.current) el.scrollTop = el.scrollHeight;
  }, [follow, lines]);

  return (
    <div
      ref={box}
      role={live ? "log" : undefined}
      aria-label={label}
      tabIndex={live ? 0 : undefined}
      onScroll={(e) => {
        const el = e.currentTarget;
        atBottom.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24;
      }}
      className={cx("overflow-auto bg-inset py-2 font-mono text-xs leading-5 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus", className)}
    >
      {lines.map((line, i) => {
        const tone = line.tone ?? "out";
        return (
          <div key={i} className={cx("flex gap-4 px-5", tones[tone])}>
            {line.time && (
              <time dateTime={line.time.toISOString()} className={cx("shrink-0 select-none tabular-nums", tone === "error" ? "text-error-fg" : "text-muted")}>
                {formatClock(line.time, { seconds: true })}
              </time>
            )}
            <span className="min-w-0 flex-1 whitespace-pre-wrap [overflow-wrap:anywhere]">
              {tone === "command" && (
                <span aria-hidden className="select-none">
                  ${" "}
                </span>
              )}
              {line.text}
              {live && i === lines.length - 1 && <Cursor />}
            </span>
          </div>
        );
      })}
      {live && lines.length === 0 && (
        <div className="px-5">
          <Cursor />
        </div>
      )}
    </div>
  );
}

function Cursor() {
  return <span aria-hidden className="ml-1 inline-block h-3.5 w-[7px] translate-y-[3px] animate-pulse bg-muted" />;
}
