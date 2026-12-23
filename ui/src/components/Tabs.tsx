import { useLayoutEffect, useRef, useState } from "react";
import { Link, matchPath, useLocation } from "react-router";
import { cx } from "./cx";
import { useScrollRow } from "./scrollRow";

export type Tab = {
  label: string;
  to: string;
  forceState?: "hover" | "focus";
};

type TabsProps = {
  tabs: Tab[];
  /** The `to` of the current tab. Without it, the tab matching the URL is current. */
  current?: string;
  "aria-label": string;
  className?: string;
};

export function Tabs({ tabs, current, className, ...props }: TabsProps) {
  const { pathname } = useLocation();
  // Without `current`, the tab with the longest path the URL starts with, so
  // Deployments stays current on a single deployment's page.
  const matched = tabs
    .filter((t) => matchPath({ path: t.to, end: false }, pathname))
    .reduce<string | undefined>((best, t) => (best === undefined || t.to.length > best.length ? t.to : best), undefined);
  const currentTo = current ?? matched;
  const list = useRef<HTMLUListElement>(null);
  const [bar, setBar] = useState<{ left: number; width: number } | null>(null);
  const [placed, setPlaced] = useState(false);
  const row = useScrollRow<HTMLElement>(currentTo);
  useLayoutEffect(() => {
    const ul = list.current;
    if (!ul) return;
    function measure() {
      const link = ul?.querySelector<HTMLElement>('a[aria-current="page"]');
      setBar(link ? { left: link.offsetLeft + 8, width: link.offsetWidth - 16 } : null);
    }
    measure();
    // Web fonts and the window's width change the labels' widths.
    const resized = new ResizeObserver(measure);
    resized.observe(ul);
    return () => resized.disconnect();
  }, [currentTo]);
  useLayoutEffect(() => {
    if (!bar || placed) return;
    const frame = requestAnimationFrame(() => setPlaced(true));
    return () => cancelAnimationFrame(frame);
  }, [bar, placed]);
  return (
    // The label lines up with the content edge; the link's 8px sides hang out.
    <nav ref={row.ref} style={row.style} className={cx("-mx-2 flex h-11 items-stretch overflow-x-auto [scrollbar-width:none]", className)} {...props}>
      <ul ref={list} className="relative flex items-stretch gap-2">
        {tabs.map((tab) => {
          const active = currentTo === tab.to;
          return (
            <li key={tab.to} className="flex items-center">
              <Link
                to={tab.to}
                aria-current={active ? "page" : undefined}
                className={cx(
                  "relative flex h-8 items-center whitespace-nowrap rounded-md px-2 text-sm transition-colors duration-100 ease-out",
                  "focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus",
                  active ? "font-medium text-fg" : tab.forceState === "hover" ? "text-fg" : "text-muted hover:text-fg",
                  tab.forceState === "focus" && "outline-2 -outline-offset-2 outline-focus",
                )}
              >
                {/* Every label holds the width of its 500 weight, so the tabs
                    don't shift when the current one turns medium. */}
                <span className="grid">
                  <span className="col-start-1 row-start-1">{tab.label}</span>
                  <span aria-hidden className="invisible col-start-1 row-start-1 font-medium">
                    {tab.label}
                  </span>
                </span>
              </Link>
            </li>
          );
        })}
        {bar && (
          // On the bar's bottom edge, 6px below the 32px links.
          <li
            aria-hidden
            className={cx(
              "pointer-events-none absolute bottom-0 left-0 h-0.5 rounded-full bg-accent",
              placed && "transition-[translate,width] duration-200 ease-out motion-reduce:transition-none",
            )}
            style={{ width: bar.width, translate: `${bar.left}px 0` }}
          />
        )}
      </ul>
    </nav>
  );
}
