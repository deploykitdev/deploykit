import { formatClock, formatFull, formatWhen } from "../format";
import { cx } from "./cx";
import { Tooltip } from "./Tooltip";

export function Time({ date, seconds, now, label, className }: { date: Date; seconds?: boolean; now?: Date; label?: (time: string) => string; className?: string }) {
  const time = seconds ? formatClock(date, { seconds: true }) : formatWhen(date, now);
  return (
    <Tooltip content={formatFull(date)}>
      <time dateTime={date.toISOString()} className={cx("tabular-nums", className)}>
        {label ? label(time) : time}
      </time>
    </Tooltip>
  );
}
