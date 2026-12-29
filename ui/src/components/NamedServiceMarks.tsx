import { Tooltip as BaseTooltip } from "@base-ui/react/tooltip";
import { useRef, useState, type KeyboardEvent, type MouseEvent, type PointerEvent } from "react";
import { cx } from "./cx";
import { floatingSurface } from "./floating";
import { byStanding, ServiceMark, type Standing } from "./ServiceMark";

export type NamedService = { name: string; machineNamed: boolean; standing: Standing; role: string; about?: string; image?: string };

const MARK = 8;
const GAP = 2;
const PITCH = MARK + GAP;

export function NamedServiceMarks({ services, label, onMouseClick }: { services: NamedService[]; label: string; onMouseClick?: (e: MouseEvent) => void }) {
  const ordered = byStanding(services, (s) => s.standing);
  const last = ordered.length - 1;
  const [active, setActive] = useState<number | null>(null);
  const marks = useRef<(HTMLSpanElement | null)[]>([]);
  const pointer = useRef("");
  const current = active === null ? undefined : ordered[active];

  const clamp = (i: number) => Math.max(0, Math.min(last, i));
  const pickNearest = (e: PointerEvent<HTMLElement>) => {
    pointer.current = e.pointerType;
    setActive(clamp(Math.floor((e.clientX - e.currentTarget.getBoundingClientRect().left + GAP / 2) / PITCH)));
  };
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.altKey || e.metaKey || e.ctrlKey) return;
    if (e.key === "ArrowRight") setActive(active === null ? 0 : clamp(active + 1));
    else if (e.key === "ArrowLeft") setActive(active === null ? last : clamp(active - 1));
    else if (e.key === "Home") setActive(0);
    else if (e.key === "End") setActive(last);
    else if (e.key === "Escape") setActive(null);
    else return;
    e.preventDefault();
  };

  return (
    <>
      <span
        role="group"
        tabIndex={0}
        aria-label={label}
        onPointerMove={pickNearest}
        onPointerDown={pickNearest}
        onPointerLeave={(e) => e.pointerType !== "touch" && setActive(null)}
        onPointerCancel={() => setActive(null)}
        onClick={(e) => pointer.current === "mouse" && onMouseClick?.(e)}
        onKeyDown={onKeyDown}
        onFocus={(e) => e.currentTarget.matches(":focus-visible") && active === null && setActive(0)}
        onBlur={() => setActive(null)}
        className={cx("focus-ring -my-2 inline-flex shrink-0 rounded py-2 select-none", onMouseClick && "cursor-pointer")}
      >
        <span aria-hidden className="inline-flex gap-0.5">
          {ordered.map((s, i) => (
            <span
              key={s.name}
              ref={(el) => {
                marks.current[i] = el;
              }}
              className={cx("flex rounded-[2px] transition-[box-shadow] duration-100 ease-out", i === active && "shadow-[0_0_0_1px_var(--surface),0_0_0_2px_var(--fg)]")}
            >
              <ServiceMark kind={s.standing} />
            </span>
          ))}
        </span>
        <span className="sr-only" aria-live="polite">
          {current && [current.name, current.role, current.about].filter(Boolean).join(", ")}
        </span>
      </span>
      <BaseTooltip.Root open={current !== undefined}>
        <BaseTooltip.Portal>
          <BaseTooltip.Positioner anchor={() => (active === null ? null : marks.current[active])} side="top" sideOffset={8} className="pointer-events-none z-50">
            <BaseTooltip.Popup aria-hidden className={cx(floatingSurface, "rounded-md")}>
              {current && <ServiceTip service={current} />}
            </BaseTooltip.Popup>
          </BaseTooltip.Positioner>
        </BaseTooltip.Portal>
      </BaseTooltip.Root>
    </>
  );
}

function ServiceTip({ service: s }: { service: NamedService }) {
  return (
    <div className="w-72 text-xs">
      <div className="px-3 py-2.5">
        <div className="flex items-center gap-2">
          <ServiceMark kind={s.standing} />
          <span className={cx("min-w-0 flex-1 truncate text-ui font-medium", s.machineNamed && "font-mono")}>{s.name}</span>
        </div>
        <p className="pl-4 text-muted">{s.role}</p>
        {s.about && <p className="mt-1 pl-4 text-pretty">{s.about}</p>}
      </div>
      {s.image && <p className="rounded-b-md border-t border-float-line bg-float-footer py-2 pr-3 pl-7 font-mono break-all text-muted">{s.image}</p>}
    </div>
  );
}
