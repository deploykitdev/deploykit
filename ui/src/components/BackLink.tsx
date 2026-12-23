import type { ReactNode } from "react";
import { Link as RouterLink } from "react-router";
import { cx } from "./cx";
import { BackIcon } from "./icons";

export function BackLink({
  to,
  forceState,
  children,
  className,
}: {
  to: string;
  forceState?: "hover";
  children: ReactNode;
  className?: string;
}) {
  return (
    <RouterLink
      to={to}
      className={cx(
        "inline-flex items-center gap-1 text-ui transition-colors duration-100 ease-out",
        forceState === "hover" ? "text-fg" : "text-muted hover:text-fg",
        "focus-visible:rounded focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus",
        className,
      )}
    >
      <BackIcon aria-hidden className="size-3.5 shrink-0" />
      {children}
    </RouterLink>
  );
}
