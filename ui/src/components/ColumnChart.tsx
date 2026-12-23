import {
  ChartLabel,
  ChartTable,
  ChartTooltip,
  chartFrame,
  chartGutters,
  chartWrapper,
  formatTick as defaultTick,
  Grid,
  ChartEmpty,
  Markers,
  useChartActive,
  type ChartGutters,
  type ChartMarker,
  type ChartThreshold,
} from "./chart";
import { cx } from "./cx";

export type Column = {
  label: string;
  /** The tooltip's heading, when it needs more: 14:00–15:00. */
  title?: string;
  value: number;
};

type ColumnChartProps = {
  data: Column[];
  label: string;
  format?: (value: number) => string;
  formatTick?: (value: number) => string;
  /** The one column in --fg, labelled with its value: an index, or "max" for the peak. */
  emphasis?: number | "max";
  threshold?: ChartThreshold;
  markers?: ChartMarker[];
  tickEvery?: number;
  width?: number;
  height?: number;
  gutters?: ChartGutters;
  /** Said in the middle when every value is 0. */
  empty?: string;
  /** Holds a column active, for the gallery; null holds none. */
  active?: number | null;
  className?: string;
};

function columnPath(x: number, w: number, top: number, bottom: number) {
  const r = Math.min(2, w / 2, bottom - top);
  return `M${x},${bottom}V${top + r}Q${x},${top} ${x + r},${top}H${x + w - r}Q${x + w},${top} ${x + w},${top + r}V${bottom}Z`;
}

export function ColumnChart({
  data,
  label,
  format = (v) => v.toLocaleString("en-GB"),
  formatTick = defaultTick,
  emphasis,
  threshold,
  markers,
  tickEvery = 1,
  width = 640,
  height = 200,
  gutters = chartGutters,
  empty = "Nothing in this range",
  active: controlled,
  className,
}: ColumnChartProps) {
  const n = data.length;
  const values = data.map((d) => d.value);
  const max = Math.max(0, ...values, threshold?.value ?? 0);
  const frame = chartFrame({ width, height, gutters, n, max });
  const peak = values.indexOf(Math.max(...values));
  const emphasised = emphasis === "max" ? peak : emphasis;
  const { active, group, svg } = useChartActive(n, frame, controlled, emphasised ?? n - 1);
  const colW = Math.max(1, frame.band * 0.7);
  const colTop = (v: number) => (v > 0 ? Math.min(frame.bottom - 1, frame.y(v)) : frame.bottom);
  const current = active !== null && active !== undefined ? data[active] : undefined;

  return (
    <div className={cx(chartWrapper, className)} style={{ width }} role="group" aria-label={label} {...group}>
      <svg width={width} height={height} viewBox={`0 0 ${width} ${height}`} className="block overflow-visible" aria-hidden {...svg}>
        <Grid frame={frame} labels={data.map((d) => d.label)} tickEvery={tickEvery} formatTick={formatTick} />
        {data.map((d, i) => (
          <path
            key={i}
            d={columnPath(frame.x(i) - colW / 2, colW, colTop(d.value), frame.bottom)}
            className={cx(
              "transition-[fill] duration-100 ease-out",
              i === active ? "fill-data-2" : i === emphasised ? "fill-fg" : "fill-data-quiet",
            )}
          />
        ))}
        <Markers frame={frame} threshold={threshold} markers={markers} />
        {Math.max(0, ...values) === 0 && <ChartEmpty frame={frame}>{empty}</ChartEmpty>}
        {emphasised !== undefined && data[emphasised] && emphasised !== active && (
          <ChartLabel x={frame.x(emphasised)} y={colTop(data[emphasised].value) - 10}>
            {format(data[emphasised].value)}
          </ChartLabel>
        )}
        <rect x={frame.left} y={0} width={frame.right - frame.left} height={height} fill="transparent" />
      </svg>
      {current && active != null && (
        <ChartTooltip x={frame.x(active)} y={colTop(current.value)} width={width}>
          <p className="text-muted">{current.title ?? current.label}</p>
          <p className="font-medium tabular-nums text-fg">{format(current.value)}</p>
        </ChartTooltip>
      )}
      <p className="sr-only" aria-live="polite">
        {current ? `${current.title ?? current.label}: ${format(current.value)}` : ""}
      </p>
      <ChartTable caption={label} head={["Time", "Value"]} rows={data.map((d) => [d.title ?? d.label, format(d.value)])} />
    </div>
  );
}
