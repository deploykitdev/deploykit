import type { ReactNode } from "react";
import { cx } from "./cx";
import type { Icon } from "./icons";

export function EmptyState({ icon: Icon, title, actions, className, children }: { icon: Icon; title: ReactNode; actions?: ReactNode; className?: string; children?: ReactNode }) {
  return (
    <div className={cx("flex flex-col items-center px-5 py-12 text-center", className)}>
      <span className="flex size-10 items-center justify-center rounded-lg border border-line bg-surface shadow-e1">
        <Icon className="size-5 text-muted" aria-hidden />
      </span>
      <h3 className="mt-4 text-sm font-semibold">{title}</h3>
      {children && <p className="mt-1 max-w-sm text-ui text-muted">{children}</p>}
      {actions && <div className="mt-5 flex items-center justify-center gap-2">{actions}</div>}
    </div>
  );
}
