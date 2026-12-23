import type { ReactNode } from "react";
import { cx } from "../../components/cx";
import { useShellHeader } from "../../pages/Shell";
import { appHeader, usePaths } from "../routes";
import type { Role, Server } from "../data";
import { byStanding, fitOn, maxMemoryMB, standing, type Standing } from "./data";

export function Page({ tab, app, children }: { tab: string; app?: { slug: string; name: string }; children: ReactNode }) {
  const paths = usePaths();
  useShellHeader(app ? appHeader(paths, app, tab) : null);
  return <>{children}</>;
}

export { AppLogo as AppIcon } from "../../components/AppLogo";

const marks: Record<Standing, string> = {
  public: "bg-fg",
  internal: "bg-data-2",
  database: "border-[1.5px] border-muted",
};

/** ServiceMark is one service as an 8px square: solid has a domain, grey is internal, hollow is a database. */
export function ServiceMark({ kind, className }: { kind: Standing; className?: string }) {
  return <span aria-hidden className={cx("size-2 shrink-0 rounded-[2px]", marks[kind], className)} />;
}

/**
 * ServiceMarks draws what an app is made of, one mark per service, so a
 * column of them compares sizes the way a bar chart does.
 */
export function ServiceMarks({ services, className }: { services: { name: string; image: string; tag: string; role: Role }[]; className?: string }) {
  return (
    <span aria-hidden className={cx("inline-flex shrink-0 items-center gap-0.5", className)}>
      {byStanding(services).map((s) => (
        <ServiceMark key={s.name} kind={standing(s)} />
      ))}
    </span>
  );
}

const legend: [Standing, string][] = [
  ["public", "Has a domain"],
  ["internal", "Internal"],
  ["database", "Database"],
];

export function MarkLegend({ className }: { className?: string }) {
  return (
    <span className={cx("flex items-center gap-4 text-xs text-muted", className)}>
      {legend.map(([kind, label]) => (
        <span key={kind} className="flex items-center gap-1.5">
          <ServiceMark kind={kind} />
          {label}
        </span>
      ))}
    </span>
  );
}

export function servicesWord(n: number) {
  return n === 1 ? "1 service" : `${n} services`;
}

/**
 * MemoryTrack draws a server's memory to one scale across servers, so 16 GB
 * is twice as long as 8 GB. Given addMB, the app sits after what is already
 * used: the same block in every server, amber where it does not fit.
 */
export function MemoryTrack({ server, addMB, className }: { server: Server; addMB?: number; className?: string }) {
  const share = (mb: number) => `${(mb / server.memoryMB) * 100}%`;
  return (
    <span aria-hidden className={cx("block", className)}>
      <span className="flex h-1.5 gap-px overflow-hidden rounded-full bg-control" style={{ width: `${(server.memoryMB / maxMemoryMB) * 100}%` }}>
        <span className="bg-data-2" style={{ width: share(server.memoryUsedMB) }} />
        {addMB !== undefined && <span className={fitOn(server, addMB).fits ? "bg-fg" : "bg-warning"} style={{ width: share(addMB) }} />}
      </span>
    </span>
  );
}
