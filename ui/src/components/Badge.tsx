import type { ReactNode } from "react";
import { cx } from "./cx";
import type { Icon } from "./icons";

export type BadgeTone = "environment" | "neutral" | "success" | "warning" | "error";

const tones: Record<BadgeTone, string> = {
  environment: "border-control text-fg",
  neutral: "border-line bg-inset text-muted",
  success: "border-success-line bg-success-tint text-success-fg",
  warning: "border-warning-line bg-warning-tint text-warning-fg",
  error: "border-error-line bg-error-tint text-error-fg",
};

export function Badge({ tone = "neutral", icon: Icon, className, children }: { tone?: BadgeTone; icon?: Icon; className?: string; children: ReactNode }) {
  return (
    <span
      className={cx(
        "inline-flex h-5 shrink-0 items-center gap-1 whitespace-nowrap rounded border px-1.5 text-xs",
        tones[tone],
        className,
      )}
    >
      {tone === "environment" && <span className="size-1.5 shrink-0 rounded-full bg-muted" aria-hidden />}
      {Icon && <Icon className={cx("size-3 shrink-0", tone === "neutral" && "text-muted")} aria-hidden />}
      {children}
    </span>
  );
}
