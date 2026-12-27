import type { ComponentProps, ReactNode } from "react";
import { IconButton } from "./Button";
import { cx } from "./cx";
import { MoreIcon } from "./icons";

// Cells are 6px each side so columns sit 12px apart, and the outer cells
// keep the card's 20px sides.
const cellPad = "px-1.5 first:pl-4 last:pr-4 sm:first:pl-5 sm:last:pr-5";

export function DataTable({ className, ...props }: ComponentProps<"table">) {
  return (
    // Clips the first and last rows' fills to the card's corners when the
    // table starts or ends the card.
    <div className="overflow-x-auto first:rounded-t-[7px] last:rounded-b-[7px] max-sm:rounded-none">
      <table className={cx("w-full border-collapse text-ui", className)} {...props} />
    </div>
  );
}

export function TableHead({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <thead>
      <tr className={cx("h-9 border-b border-line", className)}>{children}</tr>
    </thead>
  );
}

export function HeaderCell({ align = "left", className, ...props }: ComponentProps<"th"> & { align?: "left" | "right" }) {
  return (
    <th
      scope="col"
      className={cx("whitespace-nowrap text-xs font-normal text-muted", align === "right" ? "text-right" : "text-left", cellPad, className)}
      {...props}
    />
  );
}

export function TableBody(props: ComponentProps<"tbody">) {
  return <tbody {...props} />;
}

export function Row({ rich, selected, className, ...props }: ComponentProps<"tr"> & { rich?: boolean; selected?: boolean }) {
  return (
    <tr
      data-selected={selected || undefined}
      className={cx(
        "border-b border-line transition-colors duration-100 ease-out last:border-b-0",
        rich ? "h-16" : "h-14",
        selected ? "bg-hover [&>td:first-child]:shadow-[inset_2px_0_0_var(--color-fg)]" : "hover:bg-row-hover",
        className,
      )}
      {...props}
    />
  );
}

export function Cell({ align = "left", className, ...props }: ComponentProps<"td"> & { align?: "left" | "right" }) {
  return <td className={cx("align-middle", align === "right" ? "text-right tabular-nums" : "text-left", cellPad, className)} {...props} />;
}

/**
 * Below 640px a row folds: its other columns hide (`foldCell`) and `folded`
 * takes the second line, the status first, then the facts.
 */
export function RowTitle({ title, meta, folded, mono, className }: { title: ReactNode; meta?: ReactNode[]; folded?: ReactNode[]; mono?: boolean; className?: string }) {
  const line = (facts: ReactNode[], when?: string) => (
    <p className={cx("-m-1 -mt-0.5 flex min-w-0 items-center gap-3 truncate p-1 text-xs text-muted", when)}>
      {facts.map((fact, i) => (
        <span key={i} className="-m-1 shrink-0 p-1 last:shrink last:truncate">
          {fact}
        </span>
      ))}
    </p>
  );
  const hasMeta = meta && meta.length > 0;
  const hasFolded = folded && folded.length > 0;
  return (
    <div className={cx("min-w-0", className)}>
      <p className={cx("-m-1 truncate p-1 text-sm font-medium", mono && "font-mono")}>{title}</p>
      {hasMeta && line(meta, hasFolded ? "max-sm:hidden" : undefined)}
      {hasFolded && line(folded, "sm:hidden")}
    </div>
  );
}

export const foldCell = "max-sm:hidden";

/** foldTitle lets the cell holding a folded RowTitle take the room left below 640px and truncate, so the ⋯ stays in the card. */
export const foldTitle = "max-sm:w-full max-sm:max-w-0";

export function ActionHeader() {
  return (
    <th scope="col" className="w-px pr-2.5 pl-1.5 sm:pr-3.5">
      <span className="sr-only">Actions</span>
    </th>
  );
}

/**
 * Pass children (a menu trigger) to replace the plain button.
 */
export function ActionCell({ label, onClick, children }: { label: string; onClick?: () => void; children?: ReactNode }) {
  return (
    // 14px on the right so the icon, not the button's box, sits on the
    // card's 20px edge.
    <td className="w-px pr-2.5 pl-1.5 text-right sm:pr-3.5">
      {children ?? <IconButton icon={MoreIcon} label={label} size="sm" onClick={onClick} />}
    </td>
  );
}
