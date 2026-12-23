import { useLayoutEffect, useState, type ReactNode } from "react";
import { Link as RouterLink } from "react-router";
import { cx } from "./cx";
import { useScrollRow } from "./scrollRow";
import type { Icon } from "./icons";

export type Section = {
  label: string;
  to: string;
  icon?: Icon;
  count?: number;
  problem?: string;
};

export function SectionNav({ sections, current, "aria-label": label, className }: { sections: Section[]; current: string; "aria-label": string; className?: string }) {
  const row = useScrollRow<HTMLUListElement>(current);
  const [fill, setFill] = useState<{ left: number; top: number; width: number; height: number } | null>(null);
  const [placed, setPlaced] = useState(false);
  useLayoutEffect(() => {
    const ul = row.ref.current;
    if (!ul) return;
    function measure() {
      const link = ul?.querySelector<HTMLElement>('a[aria-current="page"]');
      setFill(link ? { left: link.offsetLeft, top: link.offsetTop, width: link.offsetWidth, height: link.offsetHeight } : null);
    }
    measure();
    // Web fonts and the switch between column and row move the links.
    const resized = new ResizeObserver(measure);
    resized.observe(ul);
    return () => resized.disconnect();
  }, [current]);
  useLayoutEffect(() => {
    if (!fill || placed) return;
    const frame = requestAnimationFrame(() => setPlaced(true));
    return () => cancelAnimationFrame(frame);
  }, [fill, placed]);
  return (
    <nav aria-label={label} className={cx("lg:sticky lg:top-8 lg:self-start", className)}>
      <ul
        ref={row.ref}
        style={row.style}
        className="relative -mx-4 flex gap-1 overflow-x-auto px-1.5 sm:-mx-8 sm:px-5.5 [scrollbar-width:none] lg:mx-0 lg:-ml-2.5 lg:flex-col lg:gap-0.5 lg:overflow-visible lg:px-0"
      >
        {fill && (
          // First, so the links paint over it.
          <li
            aria-hidden
            className={cx(
              "pointer-events-none absolute top-0 left-0 rounded-md bg-page-hover",
              placed && "transition-[translate,width,height] duration-200 ease-out motion-reduce:transition-none",
            )}
            style={{ width: fill.width, height: fill.height, translate: `${fill.left}px ${fill.top}px` }}
          />
        )}
        {sections.map((s) => {
          const active = s.to === current;
          const Glyph = s.icon;
          return (
            <li key={s.to} className="shrink-0">
              <RouterLink
                to={s.to}
                title={s.problem}
                aria-current={active ? "page" : undefined}
                className={cx(
                  "group relative flex h-8 items-center gap-1.5 whitespace-nowrap rounded-md px-2.5 after:absolute after:inset-x-0 after:-inset-y-1.5 lg:after:hidden text-ui transition-colors duration-100 ease-out focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus",
                  active ? "font-medium text-fg" : "text-muted hover:text-fg",
                )}
              >
                {Glyph && <Glyph aria-hidden className={cx("hidden size-4 shrink-0 transition-colors lg:block duration-100 ease-out", active ? "text-fg" : "text-subtle group-hover:text-fg")} />}
                {/* The label's bold copy, hidden, holds its width, so it doesn't move when it becomes current. */}
                <span className="grid">
                  <span className="col-start-1 row-start-1 truncate">{s.label}</span>
                  <span aria-hidden className="invisible col-start-1 row-start-1 h-0 font-medium">
                    {s.label}
                  </span>
                </span>
                {s.count !== undefined && <span className="ml-auto text-xs text-muted tabular-nums lg:pl-2">{s.count}</span>}
                {s.problem && (
                  <>
                    <span aria-hidden className="size-1.5 shrink-0 rounded-full bg-error" />
                    <span className="sr-only">, {s.problem}</span>
                  </>
                )}
              </RouterLink>
            </li>
          );
        })}
      </ul>
    </nav>
  );
}

/**
 * children is the section, from its PageHeader down.
 */
export function SectionNavPage({ "aria-label": label, sections, current, children }: { "aria-label": string; sections: Section[]; current: string; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-x-10 gap-y-6 lg:grid-cols-[192px_minmax(0,1fr)]">
      <SectionNav className="-mt-4 lg:mt-0" aria-label={label} current={current} sections={sections} />
      <div className="min-w-0">{children}</div>
    </div>
  );
}
