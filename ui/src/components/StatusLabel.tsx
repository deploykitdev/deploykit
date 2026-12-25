import type { ReactNode } from "react";
import { cx } from "./cx";
import {
  ErrorIcon,
  HealthyIcon,
  QueuedIcon,
  RunningIcon,
  StoppedIcon,
  UnreachableIcon,
  WarningIcon,
  type Icon,
} from "./icons";

export type StatusKind = "healthy" | "finished" | "running" | "queued" | "warning" | "error" | "unreachable" | "stopped";

export const statusLooks: Record<StatusKind, { icon: Icon; iconClass: string; word: string }> = {
  healthy: { icon: HealthyIcon, iconClass: "text-success", word: "text-muted" },
  finished: { icon: HealthyIcon, iconClass: "text-muted", word: "text-muted" },
  running: { icon: RunningIcon, iconClass: "text-muted animate-spin", word: "text-fg" },
  queued: { icon: QueuedIcon, iconClass: "text-muted", word: "text-muted" },
  warning: { icon: WarningIcon, iconClass: "text-warning", word: "text-fg" },
  error: { icon: ErrorIcon, iconClass: "text-error", word: "text-fg" },
  unreachable: { icon: UnreachableIcon, iconClass: "text-error", word: "text-fg" },
  stopped: { icon: StoppedIcon, iconClass: "text-muted", word: "text-muted" },
};

export function StatusLabel({ kind, size = "md", className, children }: { kind: StatusKind; size?: "md" | "sm"; className?: string; children: ReactNode }) {
  const { icon: Icon, iconClass, word } = statusLooks[kind];
  return (
    <span
      className={cx(
        "inline-flex items-center whitespace-nowrap",
        size === "md" ? "gap-1.5 text-ui" : "gap-1 text-xs",
        word,
        className,
      )}
    >
      <Icon className={cx(size === "md" ? "size-4" : "size-3.5", "shrink-0", iconClass)} aria-hidden />
      {children}
    </span>
  );
}
