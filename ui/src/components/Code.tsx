import type { ComponentProps } from "react";
import { cx } from "./cx";

export function Code({ className, ...props }: ComponentProps<"code">) {
  return <code className={cx("rounded bg-inset px-1 py-0.5 font-mono text-xs text-fg", className)} {...props} />;
}
