import { useEffect, useState } from "react";
import { Sparkline } from "./Sparkline";

const mostPoints = 120;

function thinned(values: number[]) {
  if (values.length <= mostPoints) return values;
  const per = Math.ceil(values.length / mostPoints);
  return Array.from({ length: Math.ceil(values.length / per) }, (_, i) => {
    const part = values.slice(i * per, (i + 1) * per);
    return part.reduce((sum, v) => sum + v, 0) / part.length;
  });
}

export function WideSparkline({ data, label }: { data: number[]; label: string }) {
  const [box, setBox] = useState<HTMLDivElement | null>(null);
  const [width, setWidth] = useState(0);
  useEffect(() => {
    if (!box) return;
    const observer = new ResizeObserver(([entry]) => setWidth(entry.contentRect.width));
    observer.observe(box);
    return () => observer.disconnect();
  }, [box]);
  return (
    <div ref={setBox} className="h-8 min-w-0 overflow-hidden">
      {width > 0 && <Sparkline data={thinned(data)} label={label} width={width} />}
    </div>
  );
}
