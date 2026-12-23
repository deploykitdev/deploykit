import { useId } from "react";
import { cx } from "./cx";

export function Sparkline({
  data,
  label,
  threshold,
  width = 148,
  height = 32,
  className,
}: {
  data: number[];
  label: string;
  threshold?: { value: number; label: string };
  width?: number;
  height?: number;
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

  return (
    <svg
      role="img"
      aria-label={label}
      width={width}
      height={height}
      viewBox={`0 0 ${width} ${height}`}
      className={cx("block shrink-0 overflow-visible", className)}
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
          <text x={width} y={Math.min(height - 6, Math.max(6, ty))} textAnchor="end" dominantBaseline="central" className="fill-muted text-xs" aria-hidden>
            {threshold.label}
          </text>
        </>
      ) : (
        <path d={d} fill="none" className="stroke-data" strokeWidth={1.5} strokeLinejoin="round" strokeLinecap="round" />
      )}
    </svg>
  );
}
