import { useId } from "react";
import {
  ChartLabel,
  ChartTable,
  ChartTooltip,
  chartFrame,
  chartGutters,
  chartWrapper,
  formatTick as defaultTick,
  Grid,
  Markers,
  useChartActive,
  type ChartGutters,
  type ChartMarker,
  type ChartThreshold,
} from "./chart";
import { cx } from "./cx";

export type LineSeries = {
  name: string;
  values: number[];
  tone?: "data" | "data-2";
};

type LineChartProps = {
  labels: string[];
  /** The tooltip's heading per point, when it needs more: 14:00–15:00. */
  titles?: string[];
  series: LineSeries[];
  label: string;
  format?: (value: number) => string;
  formatTick?: (value: number) => string;
  threshold?: ChartThreshold;
  markers?: ChartMarker[];
  tickEvery?: number;
  width?: number;
  height?: number;
  gutters?: ChartGutters;
  /** Holds a point active, for the gallery; null holds none. */
  active?: number | null;
  className?: string;
};

const strokes = { data: "stroke-data", "data-2": "stroke-data-2" };
const fills = { data: "fill-data", "data-2": "fill-data-2" };
const swatches = { data: "bg-data", "data-2": "bg-data-2" };

export function LineChart({
  labels,
  titles,
  series,
  label,
  format = (v) => v.toLocaleString("en-GB"),
  formatTick = defaultTick,
  threshold,
  markers,
  tickEvery = 1,
  width = 640,
  height = 200,
  gutters = chartGutters,
  active: controlled,
  className,
}: LineChartProps) {
  const id = useId();
  const n = labels.length;
  const max = Math.max(0, ...series.flatMap((s) => s.values), threshold?.value ?? 0);
  const frame = chartFrame({ width, height, gutters, n, max });
  const { active, group, svg } = useChartActive(n, frame, controlled, n - 1);
  const tone = (s: LineSeries, i: number) => s.tone ?? (i === 0 ? "data" : "data-2");
  const path = (values: number[]) => values.map((v, i) => `${i ? "L" : "M"}${frame.x(i).toFixed(2)},${frame.y(v).toFixed(2)}`).join("");
  const ty = threshold ? frame.y(threshold.value) : 0;

  // Names at the lines' ends, nudged at least 14px apart so they never overlap.
  const ends = series
    .map((s, i) => ({ name: s.name, y: frame.y(s.values[s.values.length - 1] ?? 0), i }))
    .sort((a, b) => a.y - b.y);
  for (let k = 1; k < ends.length; k++) ends[k].y = Math.max(ends[k].y, ends[k - 1].y + 14);

  const current = active !== null && active !== undefined && active < n ? active : null;
  const atPoint =
    current === null
      ? []
      : series.map((s, i) => ({ name: s.name, value: s.values[current], tone: tone(s, i) })).sort((a, b) => b.value - a.value);
  const heading = current === null ? "" : (titles?.[current] ?? labels[current]);

  return (
    <div className={cx(chartWrapper, className)} style={{ width }} role="group" aria-label={label} {...group}>
      <svg width={width} height={height} viewBox={`0 0 ${width} ${height}`} className="block overflow-visible" aria-hidden {...svg}>
        <Grid frame={frame} labels={labels} tickEvery={tickEvery} formatTick={formatTick} />
        {threshold && (
          <defs>
            <clipPath id={`${id}-above`}>
              <rect x={0} y={-4} width={width} height={ty + 4} />
            </clipPath>
            <clipPath id={`${id}-below`}>
              <rect x={0} y={ty} width={width} height={height - ty + 4} />
            </clipPath>
          </defs>
        )}
        <Markers frame={frame} threshold={threshold} markers={markers} />
        {current !== null && (
          <line
            x1={Math.round(frame.x(current)) + 0.5}
            x2={Math.round(frame.x(current)) + 0.5}
            y1={frame.top}
            y2={frame.bottom}
            className="stroke-threshold"
            strokeWidth={1}
            strokeDasharray="3 3"
          />
        )}
        {/* The first series is drawn last, so it sits on top. */}
        {[...series].reverse().map((s) => {
          const i = series.indexOf(s);
          const d = path(s.values);
          const common = { d, fill: "none", strokeWidth: 1.5, strokeLinejoin: "round" as const, strokeLinecap: "round" as const };
          return threshold ? (
            <g key={s.name}>
              <path {...common} clipPath={`url(#${id}-below)`} className={strokes[tone(s, i)]} />
              <path {...common} clipPath={`url(#${id}-above)`} className="stroke-warning" />
            </g>
          ) : (
            <path key={s.name} {...common} className={strokes[tone(s, i)]} />
          );
        })}
        {ends.map((e) => (
          <ChartLabel key={e.name} x={frame.right + 8} y={e.y} anchor="start">
            {e.name}
          </ChartLabel>
        ))}
        {current !== null &&
          series.map((s, i) => {
            const v = s.values[current];
            const over = threshold && v > threshold.value;
            return (
              <circle
                key={s.name}
                cx={frame.x(current)}
                cy={frame.y(v)}
                r={3}
                strokeWidth={1.5}
                className={cx("stroke-surface", over ? "fill-warning" : fills[tone(s, i)])}
              />
            );
          })}
        <rect x={frame.left} y={0} width={frame.right - frame.left} height={height} fill="transparent" />
      </svg>
      {current !== null && (
        <ChartTooltip x={frame.x(current)} y={frame.top} width={width} side="right">
          <p className="mb-1 text-muted">{heading}</p>
          {atPoint.map((p) => (
            <p key={p.name} className="flex items-center gap-2">
              <span aria-hidden className={cx("h-0.5 w-2.5 rounded-full", swatches[p.tone])} />
              <span className="text-muted">{p.name}</span>
              <span className="ml-auto pl-3 font-medium tabular-nums text-fg">{format(p.value)}</span>
            </p>
          ))}
        </ChartTooltip>
      )}
      <p className="sr-only" aria-live="polite">
        {current === null ? "" : `${heading}: ${atPoint.map((p) => `${p.name} ${format(p.value)}`).join(", ")}`}
      </p>
      <ChartTable
        caption={label}
        head={["Time", ...series.map((s) => s.name)]}
        rows={labels.map((l, i) => [titles?.[i] ?? l, ...series.map((s) => format(s.values[i]))])}
      />
    </div>
  );
}
