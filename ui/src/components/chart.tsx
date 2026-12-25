import { useState, type KeyboardEvent, type PointerEvent, type ReactNode } from "react";
import { cx } from "./cx";
import { floatingSurface } from "./floating";

/**
 * Charts stacked on one page keep these, so their columns and hour ticks line
 * up.
 */
export const chartGutters = { left: 44, right: 44, top: 36, bottom: 24 };
export type ChartGutters = typeof chartGutters;

export type ChartThreshold = { value: number; label: string };

/**
 * at counts in data points from the left edge: column i spans i to i+1, so
 * 14.33 is a third of the way into the fifteenth.
 */
export type ChartMarker = { at: number; label: string };

const compact = new Intl.NumberFormat("en-GB", { notation: "compact", maximumFractionDigits: 1 });
export const formatTick = (v: number) => compact.format(v);

export function niceTicks(max: number) {
  if (!(max > 0)) return [0];
  const raw = max / 3;
  const mag = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 2.5, 5, 10].map((m) => m * mag).find((s) => s >= raw) ?? 10 * mag;
  const top = Math.ceil(max / step) * step;
  const ticks: number[] = [];
  for (let t = 0; t <= top + step / 1000; t += step) ticks.push(Number(t.toPrecision(12)));
  return ticks;
}

export function chartFrame({ width, height, gutters, n, max }: { width: number; height: number; gutters: ChartGutters; n: number; max: number }) {
  const left = gutters.left;
  const right = width - gutters.right;
  const top = gutters.top;
  const bottom = height - gutters.bottom;
  const band = (right - left) / Math.max(1, n);
  const ticks = niceTicks(max);
  const yMax = ticks[ticks.length - 1] || 1;
  return {
    left,
    right,
    top,
    bottom,
    band,
    ticks,
    x: (i: number) => left + (i + 0.5) * band,
    /** A position in points from the left edge, for markers. */
    at: (at: number) => left + at * band,
    y: (v: number) => bottom - (Math.max(0, v) / yMax) * (bottom - top),
    /** The point under a pointer's x, or null over the gutters. */
    index: (px: number) => (px < left || px >= right ? null : Math.min(n - 1, Math.floor((px - left) / band))),
  };
}
export type Frame = ReturnType<typeof chartFrame>;

export function ChartEmpty({ frame, children }: { frame: Frame; children: ReactNode }) {
  return (
    <ChartLabel x={(frame.left + frame.right) / 2} y={(frame.top + frame.bottom) / 2}>
      {children}
    </ChartLabel>
  );
}

export function ChartLabel({ x, y, anchor = "middle", className, children }: { x: number; y: number; anchor?: "start" | "middle" | "end"; className?: string; children: ReactNode }) {
  return (
    <text
      x={x}
      y={y}
      textAnchor={anchor}
      dominantBaseline="central"
      strokeWidth={4}
      strokeLinejoin="round"
      className={cx("fill-muted stroke-surface text-xs [paint-order:stroke]", className)}
    >
      {children}
    </text>
  );
}

export function Grid({ frame, labels, tickEvery, formatTick: format }: { frame: Frame; labels: string[]; tickEvery: number; formatTick: (v: number) => string }) {
  return (
    <g aria-hidden>
      {frame.ticks.map((t) => {
        const y = Math.round(frame.y(t)) + 0.5;
        return (
          <g key={t}>
            <line x1={frame.left} x2={frame.right} y1={y} y2={y} className="stroke-line" strokeWidth={1} />
            <text x={frame.left - 8} y={y} textAnchor="end" dominantBaseline="central" className="fill-muted text-xs">
              {format(t)}
            </text>
          </g>
        );
      })}
      {labels.map((label, i) =>
        i % tickEvery === 0 ? (
          <text key={i} x={frame.x(i)} y={frame.bottom + 14} textAnchor="middle" dominantBaseline="central" className="fill-muted text-xs">
            {label}
          </text>
        ) : null,
      )}
    </g>
  );
}

export function Markers({ frame, threshold, markers = [] }: { frame: Frame; threshold?: ChartThreshold; markers?: ChartMarker[] }) {
  return (
    <g aria-hidden>
      {threshold && (
        <>
          <line
            x1={frame.left}
            x2={frame.right}
            y1={Math.round(frame.y(threshold.value)) + 0.5}
            y2={Math.round(frame.y(threshold.value)) + 0.5}
            className="stroke-threshold"
            strokeWidth={1}
            strokeDasharray="3 3"
          />
          <ChartLabel x={frame.right - 4} y={frame.y(threshold.value) - 9} anchor="end">
            {threshold.label}
          </ChartLabel>
        </>
      )}
      {markers.map((m) => {
        const x = Math.round(frame.at(m.at)) + 0.5;
        return (
          <g key={m.label + m.at}>
            <line x1={x} x2={x} y1={frame.top - 20} y2={frame.bottom} className="stroke-threshold" strokeWidth={1} strokeDasharray="3 3" />
            <ChartLabel x={x + 4} y={frame.top - 26} anchor="start">
              {m.label}
            </ChartLabel>
          </g>
        );
      })}
    </g>
  );
}

export function ChartTooltip({ x, y, width, side = "top", children }: { x: number; y: number; width: number; side?: "top" | "right" | "bottom"; children: ReactNode }) {
  let transform: string;
  let left = x;
  if (side === "right") {
    const flip = x > width - 160;
    left = flip ? x - 12 : x + 12;
    transform = flip ? "translateX(-100%)" : "none";
  } else {
    const centredWithinChart = `clamp(${-x}px, -50%, calc(${width - x}px - 100%))`;
    transform = `translate(${centredWithinChart}, ${side === "top" ? "calc(-100% - 8px)" : "8px"})`;
  }
  return (
    <div
      aria-hidden
      className={cx(floatingSurface, "pointer-events-none absolute z-10 w-max rounded-md px-2.5 py-1.5 text-xs")}
      style={{ left, top: y, maxWidth: width, transform }}
    >
      {children}
    </div>
  );
}

export function ChartTable({ caption, head, rows }: { caption: string; head: string[]; rows: string[][] }) {
  return (
    // The box clips, not the table: a table grows to fit its rows whatever its height.
    <div className="sr-only">
      <table>
        <caption>{caption}</caption>
        <thead>
          <tr>
            {head.map((h) => (
              <th key={h} scope="col">
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row, i) => (
            <tr key={i}>
              {row.map((cell, j) => (j === 0 ? <th key={j} scope="row">{cell}</th> : <td key={j}>{cell}</td>))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/**
 * A controlled active holds it still, for the gallery.
 */
export function useChartActive(n: number, { index }: Pick<Frame, "index">, controlled: number | null | undefined, start: number) {
  const [own, setOwn] = useState<number | null>(null);
  const active = controlled !== undefined ? controlled : own;

  function onKeyDown(e: KeyboardEvent) {
    // Alt and Cmd with an arrow belong to the browser (back, forward).
    if (e.altKey || e.metaKey || e.ctrlKey) return;
    const from = own ?? start;
    let next: number | null;
    if (e.key === "ArrowRight") next = own === null ? from : Math.min(n - 1, own + 1);
    else if (e.key === "ArrowLeft") next = own === null ? from : Math.max(0, own - 1);
    else if (e.key === "Home") next = 0;
    else if (e.key === "End") next = n - 1;
    else if (e.key === "Escape") next = null;
    else return;
    e.preventDefault();
    setOwn(next);
  }

  function pick(e: PointerEvent<SVGSVGElement>) {
    const box = e.currentTarget.getBoundingClientRect();
    setOwn(index(e.clientX - box.left));
  }

  function onPointerLeave(e: PointerEvent<SVGSVGElement>) {
    const tapped = e.pointerType === "touch";
    if (!tapped) setOwn(null);
  }

  return {
    active,
    group: {
      tabIndex: 0,
      onKeyDown,
      onFocus: (e: { currentTarget: Element }) => {
        if (e.currentTarget.matches(":focus-visible")) setOwn((v) => v ?? start);
      },
      onBlur: () => setOwn(null),
    },
    svg: { onPointerMove: pick, onPointerDown: pick, onPointerLeave, onPointerCancel: () => setOwn(null) },
  };
}

export const chartWrapper = "relative touch-pan-y touch-pinch-zoom rounded-md outline-none focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-focus";
