import type { ReactNode } from "react";
import { cx } from "./cx";

export type KeyValue = {
  label: ReactNode;
  value: ReactNode;
  mono?: boolean;
};

export function KeyValueList({ items, className }: { items: KeyValue[]; className?: string }) {
  return (
    <dl className={cx("text-ui", className)}>
      {items.map((item, i) => (
        <div key={i} className="flex h-8 items-center gap-3">
          <dt className="w-[104px] shrink-0 truncate text-muted">{item.label}</dt>
          <dd className={cx("min-w-0 flex-1 truncate text-fg", item.mono && "font-mono")}>{item.value}</dd>
        </div>
      ))}
    </dl>
  );
}
