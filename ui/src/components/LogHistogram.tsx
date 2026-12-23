import { formatClock } from "../format";
import { cx } from "./cx";

export type LogBucket = { time: Date; lines: number; errors: number };

const halo = "[text-shadow:0_0_2px_var(--surface),0_0_4px_var(--surface)]";

/**
 * LogHistogram sits above the log table: lines per minute for the range, all
 * lines in --data-quiet on top and errors in --error below, each on its own
 * baseline and scale so errors never hide in the volume.
 */
export function LogHistogram({ buckets, className }: { buckets: LogBucket[]; className?: string }) {
  const peak = buckets.reduce((best, b, i) => (b.lines > buckets[best].lines ? i : best), 0);
  const peakLines = buckets[peak]?.lines ?? 0;
  // Headroom above the peak for its label.
  const linesMax = Math.max(1, peakLines / 0.75);
  const errorsMax = Math.max(1, ...buckets.map((b) => b.errors));
  const ticks = buckets.length ? [buckets[0], buckets[Math.round((buckets.length - 1) / 2)], buckets[buckets.length - 1]] : [];
  const peakAt = buckets.length > 1 ? peak / (buckets.length - 1) : 0.5;

  return (
    <figure className={cx("flex gap-3", className)}>
      <div aria-hidden className="w-12 shrink-0 text-xs text-muted">
        <div className="flex h-20 items-end pb-0.5">Lines</div>
        <div className="mt-2 flex h-8 items-end pb-0.5">Errors</div>
      </div>
      <div aria-hidden className="min-w-0 flex-1">
        <div className="flex h-20 items-end gap-px border-b border-line">
          {buckets.map((b, i) => (
            <div key={i} className="relative flex h-full flex-1 items-end">
              <div className={cx("w-full rounded-t-[1px]", i === peak ? "bg-fg" : "bg-data-quiet")} style={{ height: `${(b.lines / linesMax) * 100}%` }} />
              {i === peak && peakLines > 0 && (
                <span
                  className={cx(
                    "absolute mb-0.5 whitespace-nowrap text-xs font-medium text-fg tabular-nums",
                    halo,
                    peakAt < 0.1 ? "left-0" : peakAt > 0.9 ? "right-0" : "left-1/2 -translate-x-1/2",
                  )}
                  style={{ bottom: `${(b.lines / linesMax) * 100}%` }}
                >
                  {b.lines.toLocaleString("en-GB")}/min
                </span>
              )}
            </div>
          ))}
        </div>
        <div className="mt-2 flex h-8 items-end gap-px border-b border-line">
          {buckets.map((b, i) => (
            <div key={i} className="flex h-full flex-1 items-end">
              {b.errors > 0 && <div className="min-h-0.5 w-full rounded-t-[1px] bg-error" style={{ height: `${(b.errors / errorsMax) * 100}%` }} />}
            </div>
          ))}
        </div>
        <div className="mt-1.5 flex justify-between text-xs text-muted tabular-nums">
          {ticks.map((b, i) => (
            <span key={i}>{formatClock(b.time)}</span>
          ))}
        </div>
      </div>
      <table className="sr-only">
        <caption>Log lines per minute</caption>
        <thead>
          <tr>
            <th scope="col">Minute</th>
            <th scope="col">Lines</th>
            <th scope="col">Errors</th>
          </tr>
        </thead>
        <tbody>
          {buckets.map((b, i) => (
            <tr key={i}>
              <th scope="row">{formatClock(b.time)}</th>
              <td>{b.lines}</td>
              <td>{b.errors}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </figure>
  );
}
