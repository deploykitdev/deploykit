import { Radio } from "@base-ui/react/radio";
import { RadioGroup } from "@base-ui/react/radio-group";
import { useId, type CSSProperties, type ReactNode } from "react";
import { cx } from "./cx";
import { RadioMark } from "./RadioGroup";
import { Skeleton, SkeletonGroup, SkeletonText } from "./Skeleton";

export type OptionTableColumn = {
  header: ReactNode;
  width: string;
  align?: "right";
  hideOnNarrow?: boolean;
};

export type OptionTableRow = {
  value: string;
  label: ReactNode;
  mono?: boolean;
  media?: ReactNode;
  facts?: ReactNode[];
  cells: ReactNode[];
  disabled?: boolean;
};

export type OptionTableBand = { band: string; title?: ReactNode; text?: ReactNode; action?: ReactNode };

export type OptionTableItem = OptionTableRow | OptionTableBand;

type OptionTableProps = {
  label: string;
  header?: ReactNode;
  columns: OptionTableColumn[];
  items: OptionTableItem[];
  value?: string | null;
  defaultValue?: string;
  onValueChange?: (value: string) => void;
  className?: string;
};

function tracks(columns: OptionTableColumn[]): CSSProperties {
  const all = (cs: OptionTableColumn[]) => `16px minmax(0,1fr) ${cs.map((c) => c.width).join(" ")}`;
  return { "--cols": all(columns.filter((c) => !c.hideOnNarrow)), "--cols-sm": all(columns) } as CSSProperties;
}

const grid = "grid grid-cols-(--cols) items-center gap-x-4 px-4 sm:grid-cols-(--cols-sm) sm:px-5";

function HeaderRow({ header, columns, style }: { header: ReactNode; columns: OptionTableColumn[]; style: CSSProperties }) {
  return (
    <div style={style} className={cx(grid, "h-9 border-b border-line text-xs text-muted")}>
      <span className="col-span-2 pl-8">{header}</span>
      {columns.map((c, i) => (
        <span key={i} className={cx(c.align === "right" && "text-right", c.hideOnNarrow && "max-sm:hidden")}>
          {c.header}
        </span>
      ))}
    </div>
  );
}

export function OptionTable({ label, header = label, columns, items, value, defaultValue, onValueChange, className }: OptionTableProps) {
  const id = useId();
  const style = tracks(columns);
  let reason: string | undefined;
  return (
    <div className={cx("overflow-hidden rounded-b-[7px] max-sm:rounded-none", className)}>
      <HeaderRow header={header} columns={columns} style={style} />
      <RadioGroup aria-label={label} {...(value === undefined ? { defaultValue } : { value })} onValueChange={(next) => onValueChange?.(next as string)}>
        {items.map((item) => {
          if ("band" in item) {
            reason = item.text ? `${id}-${item.band}` : undefined;
            return (
              <div key={`band-${item.band}`} className="flex min-h-9 items-center gap-3 border-line bg-page px-4 py-2 text-xs text-muted not-first:border-t sm:px-5">
                {item.title && <span className="shrink-0 font-medium text-fg">{item.title}</span>}
                {item.text && (
                  <span id={reason} className="min-w-0 flex-1">
                    {item.text}
                  </span>
                )}
                {item.action && <span className="ml-auto shrink-0">{item.action}</span>}
              </div>
            );
          }
          const rowId = `${id}-${item.value}`;
          const cellIds = item.cells.map((_, i) => `${rowId}-${i}`);
          return (
            <Radio.Root
              key={item.value}
              value={item.value}
              disabled={item.disabled}
              aria-labelledby={rowId}
              aria-describedby={[...cellIds, item.disabled ? reason : undefined].filter(Boolean).join(" ")}
              style={style}
              className={cx(
                grid,
                "group h-10 w-full cursor-pointer border-line text-left text-ui tabular-nums transition-colors duration-100 ease-out not-first:border-t",
                "focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus",
                "data-checked:bg-hover data-unchecked:not-data-disabled:hover:bg-row-hover data-disabled:cursor-not-allowed",
              )}
            >
              <RadioMark />
              <span id={rowId} className="flex min-w-0 items-center gap-3 group-data-disabled:text-subtle">
                {item.media}
                <span className={cx("truncate font-medium text-fg group-data-disabled:font-normal group-data-disabled:text-subtle", item.mono && "font-mono")}>{item.label}</span>
                {item.facts?.map(
                  (fact, i) =>
                    fact && (
                      <span key={i} className="truncate text-muted">
                        {fact}
                      </span>
                    ),
                )}
              </span>
              {item.cells.map((cell, i) => (
                <span key={i} id={cellIds[i]} className={cx("min-w-0 truncate group-data-disabled:text-subtle", columns[i].align === "right" && "text-right", columns[i].hideOnNarrow && "max-sm:hidden")}>
                  {cell}
                </span>
              ))}
            </Radio.Root>
          );
        })}
      </RadioGroup>
    </div>
  );
}

export function OptionTableSkeleton({ label, header = label, columns, rows }: { label: string; header?: ReactNode; columns: OptionTableColumn[]; rows: number }) {
  const style = tracks(columns);
  return (
    <SkeletonGroup label={label} className="overflow-hidden rounded-b-[7px] max-sm:rounded-none">
      <HeaderRow header={header} columns={columns} style={style} />
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} style={style} className={cx(grid, "h-10 border-line not-first:border-t")}>
          <Skeleton className="size-4 rounded-full" />
          <SkeletonText width={[120, 96, 140, 104, 128, 112][i % 6]} />
          {columns.map((c, j) => (
            <SkeletonText key={j} width="100%" className={cx(c.hideOnNarrow && "max-sm:hidden")} />
          ))}
        </div>
      ))}
    </SkeletonGroup>
  );
}
