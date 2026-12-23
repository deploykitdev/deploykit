import type { ComponentProps } from "react";
import { cx } from "./cx";

/** A chord is one key: ⌘K, not ⌘ then K. */
export function Kbd({ className, ...props }: ComponentProps<"kbd">) {
  return (
    <kbd
      className={cx(
        "inline-flex h-5 min-w-5 items-center justify-center rounded border border-line px-1 font-sans text-xs text-muted",
        className,
      )}
      {...props}
    />
  );
}
