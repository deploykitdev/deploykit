import type { ComponentProps } from "react";
import { cx } from "./cx";
import { useFieldControl } from "./Field";
import { boxClass, type ForcedState } from "./Input";

type TextareaProps = ComponentProps<"textarea"> & {
  mono?: boolean;
  /** Marks the value wrong. Inside a Field, its error does this. */
  invalid?: boolean;
  forceState?: ForcedState;
};

export function Textarea({ mono, invalid, forceState, disabled, rows = 4, className, id, ...props }: TextareaProps) {
  const field = useFieldControl();
  const bad = invalid ?? field?.invalid ?? false;
  return (
    <textarea
      id={id ?? field?.id}
      rows={rows}
      disabled={disabled}
      aria-invalid={bad || undefined}
      aria-describedby={field?.describedBy}
      className={cx(
        boxClass({ invalid: bad, disabled, forceState }),
        "block w-full resize-y px-2.5 py-1.5 outline-none placeholder:text-subtle",
        mono && "font-mono",
        className,
      )}
      {...props}
    />
  );
}
