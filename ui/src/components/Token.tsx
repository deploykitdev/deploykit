import type { ReactNode } from "react";
import { cx } from "./cx";
import { CloseIcon, type Icon } from "./icons";

type TokenProps = {
  children: ReactNode;
  icon?: Icon;
  mono?: boolean;
  /** Shows the remove button. */
  onRemove?: () => void;
  /** Names the remove button by what it removes: "Remove shop.example.com". */
  removeLabel?: string;
  className?: string;
};

export function Token({ children, icon: Icon, mono, onRemove, removeLabel, className }: TokenProps) {
  return (
    <span
      className={cx(
        "inline-flex h-6 max-w-full items-center gap-1 rounded border border-line bg-surface text-xs text-fg",
        Icon ? "pl-1.5" : "pl-2",
        onRemove ? "pr-0.5" : "pr-2",
        className,
      )}
    >
      {Icon && <Icon aria-hidden className="size-3.5 shrink-0 text-muted" />}
      <span className={cx("min-w-0 truncate", mono && "font-mono")}>{children}</span>
      {onRemove && (
        <button
          type="button"
          onClick={onRemove}
          aria-label={removeLabel ?? (typeof children === "string" ? `Remove ${children}` : "Remove")}
          className="focus-ring inline-flex size-5 shrink-0 items-center justify-center rounded-[3px] text-muted transition-[color,background-color] duration-100 ease-out hover:bg-hover hover:text-fg active:bg-hover-active"
        >
          <CloseIcon aria-hidden className="size-3.5" />
        </button>
      )}
    </span>
  );
}
