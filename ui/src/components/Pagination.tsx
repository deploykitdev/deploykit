import type { ReactNode } from "react";
import { Button, IconButton } from "./Button";
import { cx } from "./cx";
import { BackIcon, OpenIcon } from "./icons";

const count = new Intl.NumberFormat("en-GB");

type PaginationProps = {
  /** The first row shown, counting from 1. */
  from: number;
  to: number;
  total: number;
  /** What the rows are, plural: deployments. */
  noun: string;
  /** Omit on the first page. */
  onPrevious?: () => void;
  /** Omit on the last page. */
  onNext?: () => void;
  className?: string;
};

export function Pagination({ from, to, total, noun, onPrevious, onNext, className }: PaginationProps) {
  const pages = to - from + 1 < total;
  return (
    <div
      className={cx(
        "flex min-h-12 items-center justify-between gap-2 rounded-b-[7px] border-t border-line bg-page px-5 py-2 text-ui text-muted",
        className,
      )}
    >
      <p className="tabular-nums">
        {total === 0 ? `No ${noun}` : `Showing ${count.format(from)}–${count.format(to)} of ${count.format(total)} ${noun}`}
      </p>
      {pages && (
        <div className="flex items-center gap-1">
          <IconButton icon={BackIcon} label="Previous page" size="sm" variant="secondary" disabled={!onPrevious} onClick={onPrevious} />
          <IconButton icon={OpenIcon} label="Next page" size="sm" variant="secondary" disabled={!onNext} onClick={onNext} />
        </div>
      )}
    </div>
  );
}

type LoadMoreProps = {
  onClick: () => void;
  busy?: boolean;
  children?: ReactNode;
  className?: string;
};

export function LoadMore({ onClick, busy, children = "Load more", className }: LoadMoreProps) {
  return (
    <div className={cx("flex justify-center py-3", className)}>
      <Button onClick={onClick} busy={busy}>
        {children}
      </Button>
    </div>
  );
}
