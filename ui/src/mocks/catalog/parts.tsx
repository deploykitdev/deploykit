import { cx } from "../../components/cx";
import type { Server } from "../data";
import { maxMemoryMB } from "./data";

export function MemoryTrack({ server, className }: { server: Server; className?: string }) {
  return (
    <span aria-hidden className={cx("block", className)}>
      <span className="flex h-1.5 overflow-hidden rounded-full bg-control" style={{ width: `${(server.memoryMB / maxMemoryMB) * 100}%` }}>
        <span className="bg-data-2" style={{ width: `${(server.memoryUsedMB / server.memoryMB) * 100}%` }} />
      </span>
    </span>
  );
}
