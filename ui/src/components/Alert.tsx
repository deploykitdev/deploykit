import type { ReactNode } from "react";
import { cx } from "./cx";
import { ErrorIcon, InfoIcon, SuccessIcon, WarningIcon, type Icon } from "./icons";

export type AlertStatus = "success" | "warning" | "error" | "info";

// Info has no status colour of its own (blue is the brand's), so it is the
// neutral inset surface with a muted icon.
const statuses: Record<AlertStatus, { box: string; icon: Icon; iconClass: string; title: string }> = {
  success: { box: "border-success-line bg-success-tint", icon: SuccessIcon, iconClass: "text-success", title: "text-success-fg" },
  warning: { box: "border-warning-line bg-warning-tint", icon: WarningIcon, iconClass: "text-warning", title: "text-warning-fg" },
  error: { box: "border-error-line bg-error-tint", icon: ErrorIcon, iconClass: "text-error", title: "text-error-fg" },
  info: { box: "border-line bg-inset", icon: InfoIcon, iconClass: "text-muted", title: "text-fg" },
};

export function Alert({
  status,
  title,
  icon,
  action,
  className,
  children,
}: {
  status: AlertStatus;
  title: ReactNode;
  icon?: Icon;
  action?: ReactNode;
  className?: string;
  children?: ReactNode;
}) {
  const s = statuses[status];
  const Icon = icon ?? s.icon;
  return (
    <div
      role={status === "error" || status === "warning" ? "alert" : "status"}
      className={cx("flex items-start gap-3 rounded-lg border px-4 py-3 max-sm:flex-wrap", s.box, className)}
    >
      <Icon className={cx("mt-0.5 size-4 shrink-0", s.iconClass)} aria-hidden />
      <div className="min-w-0 flex-1 text-ui">
        <p className={cx("font-medium", s.title)}>{title}</p>
        {children && <div className="mt-0.5 text-fg">{children}</div>}
      </div>
      {action && <div className="flex shrink-0 items-center self-center max-sm:w-full max-sm:pl-7">{action}</div>}
    </div>
  );
}
