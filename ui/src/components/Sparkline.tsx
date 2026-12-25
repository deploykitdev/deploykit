import { useId, useState } from "react";
import { t } from "../lang";
import { ChartTable, ChartTooltip, chartWrapper, useChartActive } from "./chart";
import { cx } from "./cx";

export function Sparkline({
  data,
  titles,
  format,
  notes,
  label,
  threshold,
  width = 148,
  height = 32,
  active: controlled,
  className,
}: {
  data: number[];
  titles: string[];
  format: (value: number) => string;
  notes?: string[];
  label: string;
  threshold?: { value: number; label: string };
  width?: number;
  height?: number;
  active?: number | null;
  className?: string;
}) {
  const id = useId();
  // Room for half the 1.5px stroke at the top and the baseline at the bottom.
  const top = 1;
  const bottom = height - 1.5;
  const values = threshold ? [...data, threshold.value] : data;
  let min = Math.min(...values);
  let max = Math.max(...values);
  if (!Number.isFinite(min) || !Number.isFinite(max)) {
    min = 0;
    max = 1;
  }
  if (min === max) {
    min -= 1;
    max += 1;
  }
  // The threshold's label sits at the rule's right end, outside the plot,
  // so it never crosses the line: about 6.5px a character at 12px.
  const labelSpace = threshold ? Math.ceil(threshold.label.length * 6.5) + 6 : 0;
  const plot = width - labelSpace;
  const y = (v: number) => bottom - ((v - min) / (max - min)) * (bottom - top);
  const x = (i: number) => (data.length > 1 ? (i / (data.length - 1)) * plot : plot / 2);
  const d = data.map((v, i) => `${i === 0 ? "M" : "L"}${x(i).toFixed(2)},${y(v).toFixed(2)}`).join("");
  const ty = threshold ? y(threshold.value) : 0;

  const lastIndex = data.length - 1;
  const nearest = (px: number) => (lastIndex < 0 ? null : Math.min(lastIndex, Math.max(0, Math.round((px / plot) * lastIndex))));
  const { active, group, svg } = useChartActive(data.length, { index: nearest }, controlled, lastIndex);
  const current = active !== null && active in data ? active : null;
  const ruleX = current === null ? 0 : Math.min(plot, Math.round(x(current)) + 0.5);
  const over = current !== null && threshold !== undefined && data[current] > threshold.value;

  const inWords = (i: number) => (notes ? `${format(data[i])}, ${notes[i]}` : format(data[i]));
  const [announced, setAnnounced] = useState<{ point: number | null; text: string }>({ point: null, text: "" });
  if (announced.point !== current) {
    setAnnounced({ point: current, text: current === null ? "" : `${titles[current]}: ${inWords(current)}` });
  }

  return (
    <div className={cx(chartWrapper, "shrink-0", className)} style={{ width }} role="group" aria-label={label} {...group}>
      <svg
        aria-hidden
        width={width}
        height={height}
        viewBox={`0 0 ${width} ${height}`}
        className="block overflow-visible"
        {...svg}
      >
        <line x1={0} x2={plot} y1={height - 0.5} y2={height - 0.5} className="stroke-line" strokeWidth={1} />
        {threshold ? (
          <>
            <defs>
              <clipPath id={`${id}-above`}>
                <rect x={-2} y={-2} width={plot + 4} height={ty + 2} />
              </clipPath>
              <clipPath id={`${id}-below`}>
                <rect x={-2} y={ty} width={plot + 4} height={height - ty + 2} />
              </clipPath>
            </defs>
            <line x1={0} x2={plot} y1={ty} y2={ty} className="stroke-threshold" strokeWidth={1} strokeDasharray="3 3" />
            <path d={d} clipPath={`url(#${id}-below)`} fill="none" className="stroke-data" strokeWidth={1.5} strokeLinejoin="round" strokeLinecap="round" />
            <path d={d} clipPath={`url(#${id}-above)`} fill="none" className="stroke-warning" strokeWidth={1.5} strokeLinejoin="round" strokeLinecap="round" />
            <text x={width} y={Math.min(height - 6, Math.max(6, ty))} textAnchor="end" dominantBaseline="central" className="fill-muted text-xs">
              {threshold.label}
            </text>
          </>
        ) : (
          <path d={d} fill="none" className="stroke-data" strokeWidth={1.5} strokeLinejoin="round" strokeLinecap="round" />
        )}
        {current !== null && (
          <>
            <line x1={ruleX} x2={ruleX} y1={0} y2={height} className="stroke-threshold" strokeWidth={1} strokeDasharray="3 3" />
            <circle cx={x(current)} cy={y(data[current])} r={3} strokeWidth={1.5} className={cx("stroke-surface", over ? "fill-warning" : "fill-data")} />
          </>
        )}
        <rect width={width} height={height} fill="transparent" />
      </svg>
      {current !== null && (
        <ChartTooltip x={x(current)} y={height} width={width} side="bottom">
          <p className="text-muted">{titles[current]}</p>
          <p className="font-medium tabular-nums text-fg">{format(data[current])}</p>
          {notes && <p className="tabular-nums text-muted">{notes[current]}</p>}
        </ChartTooltip>
      )}
      <p className="sr-only" aria-live="polite">
        {announced.text}
      </p>
      <ChartTable caption={label} head={[t("Time"), t("Value")]} rows={data.map((_, i) => [titles[i], inWords(i)])} />
    </div>
  );
}
