import { createContext, useContext, useEffect, useState, type CSSProperties, type ReactNode } from "react";
import { cx } from "./cx";

const delayMs = 300;

const GroupVisible = createContext<boolean | null>(null);

function useShownAfterDelay(enabled: boolean) {
  const [shown, setShown] = useState(false);
  useEffect(() => {
    if (!enabled) return;
    const timer = setTimeout(() => setShown(true), delayMs);
    return () => clearTimeout(timer);
  }, [enabled]);
  return shown;
}

/**
 * Its pieces stay invisible, still taking their space, for the first 300ms,
 * then all appear together, so a fast load never flashes.
 */
export function SkeletonGroup({ label, className, children }: { label: string; className?: string; children: ReactNode }) {
  const shown = useShownAfterDelay(true);
  return (
    <div role="status" aria-busy aria-label={label} className={className}>
      <GroupVisible.Provider value={shown}>{children}</GroupVisible.Provider>
    </div>
  );
}

function usePieceVisible() {
  const group = useContext(GroupVisible);
  const own = useShownAfterDelay(group === null);
  return group ?? own;
}

/**
 * Outside a SkeletonGroup it waits its own 300ms.
 */
export function Skeleton({ className, style }: { className?: string; style?: CSSProperties }) {
  const visible = usePieceVisible();
  return <span aria-hidden className={cx("block rounded bg-hover", !visible && "invisible", className)} style={style} />;
}

const lines = {
  sm: "h-5", // 14/20: row titles
  ui: "h-5", // 13/20: body
  xs: "h-4", // 12/16: meta
  metric: "h-7", // 24/28
};

/**
 * SkeletonText stands in for one line of text at its role's line height,
 * so the text replaces it without a shift. width is how much of the line
 * it fills: "60%" or 120.
 */
export function SkeletonText({ size = "ui", width = "60%", className }: { size?: keyof typeof lines; width?: number | string; className?: string }) {
  const bar = size === "metric" ? "h-5" : size === "xs" ? "h-2" : "h-2.5";
  return (
    <span aria-hidden className={cx("flex items-center", lines[size], className)}>
      <Skeleton className={bar} style={{ width }} />
    </span>
  );
}
