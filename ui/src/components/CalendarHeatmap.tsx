import { useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type MouseEvent, type ReactNode } from "react";
import { useNavigate } from "react-router";
import { formatDay } from "../format";
import { ChartTable, ChartTooltip, chartWrapper } from "./chart";
import { cx } from "./cx";
import { Tooltip } from "./Tooltip";

/** date is a local calendar day, YYYY-MM-DD, so no timezone moves it. */
export type CalendarDay = { date: string; value: number };

export type CalendarTone = "mono" | "color";

type CalendarHeatmapProps = {
  /** The days that have a count, in any order; days left out count as zero. */
  data: CalendarDay[];
  /** The first and last day to draw, YYYY-MM-DD. They default to the first and last day in data. */
  from?: string;
  to?: string;
  /** The day counting began, such as when the team was made. Days before it are drawn as outlines, not as zero. */
  since?: string;
  label: string;
  format?: (value: number) => string;
  /** The highest count of the first two shades; anything above is the darkest. Worked out from the data when left out. */
  levels?: [number, number];
  /** mono, the default, is the neutral --data ramp; color is green, for an activity calendar. */
  tone?: CalendarTone;
  href?: (date: string) => string;
  /** Said under the grid, in place of the legend, when every day is zero. */
  empty?: string;
  note?: ReactNode;
  /** Holds one day active, YYYY-MM-DD, for the gallery. */
  active?: string | null;
  className?: string;
};

const CELL = 13;
const GAP = 3;
const PITCH = CELL + GAP;
const LABELS = 32;
const MONTHS = 20;

const tones: Record<CalendarTone, string[]> = {
  mono: [
    "bg-line",
    "bg-[color-mix(in_oklab,var(--data)_36%,var(--line))]",
    "bg-[color-mix(in_oklab,var(--data)_68%,var(--line))]",
    "bg-data",
  ],
  color: [
    "bg-line",
    "bg-[color-mix(in_oklab,var(--color-green-600)_36%,var(--line))] dark:bg-[color-mix(in_oklab,var(--color-green-500)_36%,var(--line))]",
    "bg-[color-mix(in_oklab,var(--color-green-600)_68%,var(--line))] dark:bg-[color-mix(in_oklab,var(--color-green-500)_68%,var(--line))]",
    "bg-green-600 dark:bg-green-500",
  ],
};
const weekdayLabels = ["Mon", "", "Wed", "", "Fri", "", ""];
const weekdayHeads = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];
const monthName = new Intl.DateTimeFormat("en-GB", { month: "short" });

/** parseDay reads YYYY-MM-DD as a local day. */
export function parseDay(key: string) {
  const [y, m, d] = key.split("-").map(Number);
  return new Date(y, m - 1, d);
}

/** dayKey writes a local day as YYYY-MM-DD. */
export function dayKey(d: Date) {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

const row = (d: Date) => (d.getDay() + 6) % 7;

function levelsFor(values: number[]): [number, number] {
  const counts = values.filter((v) => v > 0).sort((a, b) => a - b);
  if (counts.length === 0) return [1, 2];
  const at = (q: number) => counts[Math.min(counts.length - 1, Math.floor(q * counts.length))];
  const low = at(0.5);
  return [low, Math.max(low + 1, at(0.85))];
}

const range = (lo: number, hi: number) => (lo === hi ? `${lo}` : `${lo}–${hi}`);

type Day = { date: Date; key: string; value: number; before: boolean };

/**
 * It shows as many of the latest weeks as fit its width.
 */
export function CalendarHeatmap({
  data,
  from,
  to,
  since,
  label,
  format = (v) => v.toLocaleString("en-GB"),
  levels,
  tone = "mono",
  href,
  empty = "Nothing yet",
  note,
  active: controlled,
  className,
}: CalendarHeatmapProps) {
  const navigate = useNavigate();
  const box = useRef<HTMLDivElement>(null);
  const [room, setRoom] = useState<number | null>(null);
  const [own, setOwn] = useState<string | null>(null);
  const fills = tones[tone];

  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const observer = new ResizeObserver(([entry]) => setRoom(entry.contentRect.width));
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  const all = useMemo(() => {
    const keys = data.map((d) => d.date).sort();
    const today = dayKey(new Date());
    const first = parseDay(from ?? keys[0] ?? today);
    const last = parseDay(to ?? keys[keys.length - 1] ?? today);
    const counts = new Map(data.map((d) => [d.date, d.value]));
    const days: Day[] = [];
    for (let d = first; d <= last; d = new Date(d.getFullYear(), d.getMonth(), d.getDate() + 1)) {
      const key = dayKey(d);
      days.push({ date: d, key, value: counts.get(key) ?? 0, before: since !== undefined && key < since });
    }
    return days;
  }, [data, from, to, since]);

  const lead = all.length ? row(all[0].date) : 0;
  const weeksAll = Math.ceil((all.length + lead) / 7);
  const fit = room === null ? weeksAll : Math.max(1, Math.floor((room - LABELS + GAP) / PITCH));
  const dropWeeks = Math.max(0, weeksAll - fit);
  const days = useMemo(() => (dropWeeks ? all.slice(dropWeeks * 7 - lead) : all), [all, dropWeeks, lead]);
  const shift = dropWeeks ? 0 : lead;
  const weeks = Math.ceil((days.length + shift) / 7);
  const slot = (i: number) => ({ col: Math.floor((i + shift) / 7), row: (i + shift) % 7 });
  const gridWidth = Math.max(0, weeks * PITCH - GAP);
  const width = LABELS + gridWidth;
  const today = days.length ? days[days.length - 1].date : new Date();

  const [low, mid] = levels ?? levelsFor(days.map((d) => d.value));
  const level = (v: number) => (v === 0 ? 0 : v <= low ? 1 : v <= mid ? 2 : 3);
  const legend = ["None", range(1, low), range(low + 1, mid), `${mid + 1} or more`];

  // A month is named over the first week whose Monday falls in it, and the
  // month the calendar opens in when it has room before the next name.
  const months: { col: number; name: string }[] = [];
  days.forEach((d, i) => {
    const s = slot(i);
    if (s.row === 0 && d.date.getDate() <= 7) months.push({ col: s.col, name: monthName.format(d.date).slice(0, 3) });
  });
  if (days.length && (months.length === 0 || months[0].col >= 3)) months.unshift({ col: 0, name: monthName.format(days[0].date).slice(0, 3) });

  const index = useMemo(() => new Map(days.map((d, i) => [d.key, i])), [days]);
  const activeKey = controlled !== undefined ? controlled : own;
  const active = activeKey != null ? index.get(activeKey) : undefined;
  const current = active !== undefined ? days[active] : undefined;
  const at = active !== undefined ? slot(active) : undefined;
  const total = days.reduce((sum, d) => sum + d.value, 0);
  const peak = days.reduce<Day | undefined>((a, b) => (b.value > 0 && (!a || b.value >= a.value) ? b : a), undefined);

  const pick = (i: number | undefined) => setOwn(i === undefined || days[i].before ? null : days[i].key);

  function onKeyDown(e: KeyboardEvent) {
    if (e.altKey || e.metaKey || e.ctrlKey || days.length === 0) return;
    if (e.key === "Enter" && current && href) {
      navigate(href(current.key));
      return;
    }
    const last = days.length - 1;
    const step: Record<string, number> = { ArrowUp: -1, ArrowDown: 1, ArrowLeft: -7, ArrowRight: 7 };
    let next: number | null;
    // A move that would leave the grid stays put, so the weekday never changes under you.
    if (e.key in step) next = active === undefined ? last : active + step[e.key] < 0 || active + step[e.key] > last ? active : active + step[e.key];
    else if (e.key === "Home") next = 0;
    else if (e.key === "End") next = last;
    else if (e.key === "Escape") next = null;
    else return;
    e.preventDefault();
    setOwn(next === null ? null : days[next].key);
  }

  function dayAt(e: MouseEvent<HTMLDivElement>) {
    const r = e.currentTarget.getBoundingClientRect();
    const col = Math.floor((e.clientX - r.left + GAP / 2) / PITCH);
    const rw = Math.min(6, Math.max(0, Math.floor((e.clientY - r.top + GAP / 2) / PITCH)));
    const i = col * 7 + rw - shift;
    return i >= 0 && i < days.length ? i : undefined;
  }

  const table = useMemo(() => {
    const rows: string[][] = [];
    const end = days.length ? days[days.length - 1].date : new Date();
    days.forEach((d, i) => {
      const col = Math.floor((i + shift) / 7);
      const r = (i + shift) % 7;
      if (!rows[col]) rows[col] = [formatDay(d.date, end), "", "", "", "", "", "", ""];
      rows[col][r + 1] = d.before ? "" : String(d.value);
    });
    return rows;
  }, [days, shift]);

  const summary = total === 0 ? empty : `${format(total)} in all${peak ? `, the most ${format(peak.value)} on ${formatDay(peak.date, today)}` : ""}.`;

  return (
    <div ref={box} className={cx("w-full min-w-0", className)}>
      <div
        role="group"
        aria-label={label}
        aria-description={summary}
        tabIndex={0}
        onKeyDown={onKeyDown}
        onFocus={(e) => {
          if (e.currentTarget.matches(":focus-visible") && own === null && days.length) setOwn(days[days.length - 1].key);
        }}
        onBlur={() => setOwn(null)}
        className={cx(chartWrapper, "select-none")}
        style={{ width }}
      >
        <div aria-hidden className="relative text-xs text-muted" style={{ height: MONTHS, marginLeft: LABELS }}>
          {months.map((m) => (
            <span key={m.col} className="absolute top-0" style={{ left: m.col * PITCH }}>
              {m.name}
            </span>
          ))}
        </div>
        <div className="flex" aria-hidden>
          <div className="grid shrink-0 text-xs text-muted" style={{ width: LABELS, gridTemplateRows: `repeat(7, ${CELL}px)`, rowGap: GAP }}>
            {weekdayLabels.map((d, i) => (
              <span key={i} style={{ lineHeight: `${CELL}px` }}>
                {d}
              </span>
            ))}
          </div>
          <div
            className={cx("relative", href && "cursor-pointer")}
            style={{ width: gridWidth, height: 7 * PITCH - GAP }}
            onPointerMove={(e) => pick(dayAt(e))}
            onPointerDown={(e) => pick(dayAt(e))}
            onPointerLeave={(e) => {
              const tapped = e.pointerType === "touch";
              if (!tapped) setOwn(null);
            }}
            onPointerCancel={() => setOwn(null)}
            onClick={(e) => {
              const i = dayAt(e);
              if (href && i !== undefined && !days[i].before) navigate(href(days[i].key));
            }}
          >
            {days.map((d, i) => {
              const s = slot(i);
              return (
                <span
                  key={d.key}
                  className={cx(
                    "absolute rounded-[2px] transition-[box-shadow] duration-100 ease-out forced-color-adjust-none",
                    d.before ? "shadow-[inset_0_0_0_1px_var(--line)]" : fills[level(d.value)],
                    i === active && "shadow-[0_0_0_1px_var(--surface),0_0_0_2px_var(--fg)]",
                  )}
                  style={{ left: s.col * PITCH, top: s.row * PITCH, width: CELL, height: CELL }}
                />
              );
            })}
          </div>
        </div>
        {total === 0 ? (
          <p className="mt-3 text-xs text-muted" style={{ marginLeft: LABELS }}>
            {empty}
          </p>
        ) : (
          <div className="mt-3 flex items-center justify-end text-xs text-muted" style={{ gap: GAP }}>
            {note && (
              <span className="mr-auto truncate pr-3 text-ui">
                {note}
              </span>
            )}
            <span aria-hidden className="mr-1">
              Less
            </span>
            {fills.map((fill, i) => (
              <Tooltip key={fill} content={`${legend[i]} a day`}>
                <span aria-label={`${legend[i]} a day`} className={cx("rounded-[2px] forced-color-adjust-none", fill)} style={{ width: CELL, height: CELL }} />
              </Tooltip>
            ))}
            <span aria-hidden className="ml-1">
              More
            </span>
          </div>
        )}
        {current && at && (
          <ChartTooltip x={LABELS + at.col * PITCH + CELL / 2} y={MONTHS + at.row * PITCH - 2} width={width}>
            <p className="text-muted">{formatDay(current.date, today)}</p>
            <p className="font-medium tabular-nums text-fg">{format(current.value)}</p>
          </ChartTooltip>
        )}
        <p className="sr-only" aria-live="polite">
          {current ? `${formatDay(current.date, today)}: ${format(current.value)}` : ""}
        </p>
        <ChartTable caption={label} head={["Week of", ...weekdayHeads]} rows={table} />
      </div>
    </div>
  );
}
