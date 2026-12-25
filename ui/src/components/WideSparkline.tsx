import { useEffect, useState } from "react";
import { Sparkline } from "./Sparkline";

const mostPoints = 120;

function thinned(values: number[]) {
  const per = Math.max(1, Math.ceil(values.length / mostPoints));
  return Array.from({ length: Math.ceil(values.length / per) }, (_, i) => {
    const first = i * per;
    const part = values.slice(first, first + per);
    return { first, last: first + part.length - 1, average: part.reduce((sum, v) => sum + v, 0) / part.length };
  });
}

type WideSparklineProps = {
  data: number[];
  title: (first: number, last: number) => string;
  format: (value: number) => string;
  note?: (first: number, last: number) => string;
  label: string;
};

export function WideSparkline({ data, title, format, note, label }: WideSparklineProps) {
  const [box, setBox] = useState<HTMLDivElement | null>(null);
  const [width, setWidth] = useState(0);
  useEffect(() => {
    if (!box) return;
    const observer = new ResizeObserver(([entry]) => setWidth(entry.contentRect.width));
    observer.observe(box);
    return () => observer.disconnect();
  }, [box]);
  const points = thinned(data);
  return (
    <div ref={setBox} className="h-8 min-w-0">
      {width > 0 && (
        <Sparkline
          data={points.map((p) => p.average)}
          titles={points.map((p) => title(p.first, p.last))}
          format={format}
          notes={note && points.map((p) => note(p.first, p.last))}
          label={label}
          width={width}
        />
      )}
    </div>
  );
}
