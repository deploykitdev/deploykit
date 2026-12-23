import type { ReactNode } from "react";
import { cx } from "./cx";

type FilterBarProps = {
  search?: ReactNode;
  children?: ReactNode;
  end?: ReactNode;
  className?: string;
};

export function FilterBar({ search, children, end, className }: FilterBarProps) {
  return (
    <div role="group" aria-label="Filters" className={cx("mb-4 flex flex-wrap items-center gap-2", className)}>
      {search && <div className="w-full sm:w-[280px]">{search}</div>}
      {children}
      {end && <div className="ml-auto flex items-center">{end}</div>}
    </div>
  );
}
