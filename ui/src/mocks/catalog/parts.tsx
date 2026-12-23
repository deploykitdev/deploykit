import type { ReactNode } from "react";
import { cx } from "../../components/cx";
import { useShellHeader } from "../../pages/Shell";
import { appHeader, usePaths } from "../routes";
import type { Server } from "../data";
import { fitOn, maxMemoryMB } from "./data";

export function Page({ tab, app, children }: { tab: string; app?: { slug: string; name: string }; children: ReactNode }) {
  const paths = usePaths();
  useShellHeader(app ? appHeader(paths, app, tab) : null);
  return <>{children}</>;
}

export { AppLogo as AppIcon } from "../../components/AppLogo";
export { MarkLegend, ServiceMark, ServiceMarks } from "../../components/ServiceMark";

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
