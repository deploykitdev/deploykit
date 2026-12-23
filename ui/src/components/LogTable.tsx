import { useId, useState, type ReactNode } from "react";
import { formatClock, formatFull } from "../format";
import { cx } from "./cx";
import { ErrorIcon, PausedIcon, WarningIcon } from "./icons";
import { LinkButton } from "./Link";
import { LogLines } from "./LogLines";
import { Tooltip } from "./Tooltip";

export type LogLevelName = "error" | "warning" | "info" | "debug";

const levels: Record<LogLevelName, { word: string; icon?: typeof ErrorIcon; iconClass?: string; wordClass: string }> = {
  error: { word: "Error", icon: ErrorIcon, iconClass: "text-error", wordClass: "text-fg" },
  warning: { word: "Warning", icon: WarningIcon, iconClass: "text-warning", wordClass: "text-fg" },
  info: { word: "Info", wordClass: "text-muted" },
  debug: { word: "Debug", wordClass: "text-muted" },
};

export function LogLevel({ level, className }: { level: LogLevelName; className?: string }) {
  const { word, icon: Icon, iconClass, wordClass } = levels[level];
  return (
    <span className={cx("inline-flex items-center gap-1.5", wordClass, className)}>
      <span className="flex size-3.5 shrink-0 items-center justify-center">{Icon && <Icon aria-hidden className={cx("size-3.5", iconClass)} />}</span>
      {word}
    </span>
  );
}

export type LogRow = {
  id: string;
  time: Date;
  level: LogLevelName;
  host: string;
  source: string;
  message: string;
  /** The stack trace, one frame a line. */
  trace?: string[];
  request?: { label: string; value: ReactNode }[];
};

const columns = "grid grid-cols-[92px_72px_68px_40px_minmax(0,1fr)] items-center gap-3";

/**
 * Opening a row pauses the live tail (the caller stops adding rows while openId
 * is set, and the switch stays on); a strip above the rows is the one place
 * that says so, with how many lines wait and "Show them", which closes the row.
 */
export function LogTable({
  rows,
  live,
  openId: openProp,
  defaultOpenId = null,
  onOpenChange,
  waiting = 0,
  onShowWaiting,
  className,
}: {
  rows: LogRow[];
  live?: boolean;
  openId?: string | null;
  defaultOpenId?: string | null;
  onOpenChange?: (id: string | null) => void;
  /** Lines that arrived while the tail was paused. */
  waiting?: number;
  onShowWaiting?: () => void;
  className?: string;
}) {
  const id = useId();
  const [openState, setOpenState] = useState<string | null>(defaultOpenId);
  const openId = openProp !== undefined ? openProp : openState;
  function setOpen(next: string | null) {
    setOpenState(next);
    onOpenChange?.(next);
  }
  const paused = live && openId !== null && rows.some((r) => r.id === openId);

  return (
    // Clips the strip and the first and last rows' fills to the card's corners.
    <div className={cx("overflow-hidden font-mono text-xs first:rounded-t-[7px] last:rounded-b-[7px]", className)}>
      {paused && (
        <div className="flex h-9 items-center gap-1.5 border-b border-line bg-page px-5 font-sans text-ui text-muted">
          <PausedIcon className="size-4 shrink-0" aria-hidden />
          <p role="status" className="min-w-0 flex-1 truncate">
            Live tail paused while a line is open ·{" "}
            {waiting === 0 ? "no new lines yet" : waiting === 1 ? "1 new line" : `${waiting.toLocaleString("en-GB")} new lines`}
          </p>
          {waiting > 0 && (
            <LinkButton
              className="shrink-0"
              onClick={() => {
                setOpen(null);
                onShowWaiting?.();
              }}
            >
              Show them
            </LinkButton>
          )}
        </div>
      )}
      <ul>
        {rows.map((row, i) => {
          const isOpen = row.id === openId;
          const panel = `${id}-${i}`;
          return (
            <li key={row.id} className="border-b border-line last:border-b-0">
              <button
                type="button"
                aria-expanded={isOpen}
                aria-controls={isOpen ? panel : undefined}
                onClick={() => setOpen(isOpen ? null : row.id)}
                className={cx(
                  columns,
                  "h-8 w-full px-5 text-left transition-colors duration-100 ease-out focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus",
                  isOpen ? "bg-hover shadow-[inset_2px_0_0_var(--color-fg)]" : "hover:bg-row-hover",
                )}
              >
                <Tooltip content={formatFull(row.time)}>
                  <time dateTime={row.time.toISOString()} className="text-muted tabular-nums">
                    {formatClock(row.time, { milliseconds: true })}
                  </time>
                </Tooltip>
                <LogLevel level={row.level} />
                <span className="truncate text-muted">{row.host}</span>
                <span className="truncate text-muted">{row.source}</span>
                <span className="truncate text-fg">{row.message}</span>
              </button>
              {isOpen && (
                <div id={panel} className="flex flex-col gap-4 border-t border-line px-5 py-4">
                  <p className="whitespace-pre-wrap text-fg [overflow-wrap:anywhere]">{row.message}</p>
                  {row.trace && row.trace.length > 0 && (
                    <div>
                      <h4 className="mb-1.5 font-sans text-xs text-muted">Trace</h4>
                      <LogLines
                        lines={row.trace.map((text, j) => ({ text, tone: j === 0 ? "out" : "dim" }))}
                        className="rounded-md border border-line"
                      />
                    </div>
                  )}
                  {row.request && row.request.length > 0 && (
                    <div>
                      <h4 className="mb-1 font-sans text-xs text-muted">Request</h4>
                      <dl className="grid grid-cols-[104px_minmax(0,1fr)]">
                        {row.request.map((r) => (
                          <div key={r.label} className="col-span-2 grid h-8 grid-cols-subgrid items-center border-b border-line last:border-b-0">
                            <dt className="font-sans text-ui text-muted">{r.label}</dt>
                            <dd className="truncate text-fg">{r.value}</dd>
                          </div>
                        ))}
                      </dl>
                    </div>
                  )}
                </div>
              )}
            </li>
          );
        })}
      </ul>
    </div>
  );
}
