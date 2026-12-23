import type { ReactNode } from "react";
import { Link as RouterLink } from "react-router";
import { buttonClass } from "./Button";
import { cx } from "./cx";
import { ErrorIcon, HealthyIcon, UnreachableIcon, WarningIcon } from "./icons";
import { Time } from "./Time";

export type AttentionKind = "unreachable" | "error" | "warning";

export type AttentionItem = {
  id: string;
  kind: AttentionKind;
  title: ReactNode;
  description: ReactNode;
  since: Date;
  /** Within a kind, a lower rank comes first, then the newest: a disk that fills in 8 days before one at 82%. 0 by default. */
  rank?: number;
  action: { label: string; to: string };
};

const kinds: Record<AttentionKind, { icon: typeof ErrorIcon; className: string; word: string; rank: number }> = {
  unreachable: { icon: UnreachableIcon, className: "text-error", word: "Unreachable", rank: 0 },
  error: { icon: ErrorIcon, className: "text-error", word: "Failed", rank: 1 },
  warning: { icon: WarningIcon, className: "text-warning", word: "Warning", rank: 2 },
};

/** sortAttention puts the worst first (unreachable, failed, warning), then by rank and newest first within each. */
export function sortAttention(items: AttentionItem[]) {
  return [...items].sort(
    (a, b) => kinds[a.kind].rank - kinds[b.kind].rank || (a.rank ?? 0) - (b.rank ?? 0) || b.since.getTime() - a.since.getTime(),
  );
}

/**
 * With limit, it shows only the worst that many; the card around it links to
 * the rest. floating is for a popover: rows split by the floating border, as
 * ProblemsStatus uses it.
 */
export function AttentionList({ items, now, limit, floating, className }: { items: AttentionItem[]; now?: Date; limit?: number; floating?: boolean; className?: string }) {
  if (items.length === 0) {
    return (
      <p className={cx("flex h-16 items-center gap-2.5 px-5 text-ui text-muted", className)}>
        <HealthyIcon aria-hidden className="size-4 shrink-0 text-success" />
        Nothing needs you. Problems show up here as they happen.
      </p>
    );
  }
  return (
    <ul className={cx("flex flex-col", className)}>
      {sortAttention(items).slice(0, limit).map((item) => {
        const kind = kinds[item.kind];
        return (
          <li key={item.id} className={cx("flex h-16 items-center gap-3 border-b px-5 last:border-b-0", floating ? "border-float-line" : "border-line")}>
            <div className="grid min-w-0 flex-1 grid-cols-[16px_minmax(0,1fr)] items-center gap-x-2.5 gap-y-0.5">
              <kind.icon aria-hidden className={cx("size-4", kind.className)} />
              <p className="truncate text-sm font-medium">
                <span className="sr-only">{kind.word}: </span>
                {item.title}
              </p>
              <p className="col-start-2 flex min-w-0 gap-3 text-xs text-muted">
                <span className="truncate">{item.description}</span>
                <span className="shrink-0">
                  Since <Time date={item.since} now={now} />
                </span>
              </p>
            </div>
            <RouterLink to={item.action.to} className={buttonClass({ size: "sm" })}>
              {item.action.label}
            </RouterLink>
          </li>
        );
      })}
    </ul>
  );
}
