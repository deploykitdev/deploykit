import type { ComponentProps, ReactNode } from "react";
import { cx } from "./cx";
import { useFieldControl } from "./Field";
import type { Icon } from "./icons";

export type ForcedState = "hover" | "focus";

type BoxState = { invalid?: boolean; disabled?: boolean; forceState?: ForcedState };

export function boxClass({ invalid, disabled, forceState }: BoxState = {}) {
  const base = "rounded-md border text-ui transition-[border-color,box-shadow] duration-100 ease-out";
  if (disabled) return cx(base, "cursor-not-allowed border-control bg-inset text-muted");
  // One border colour per state, so no two border utilities compete.
  let state: string;
  if (forceState === "focus") state = invalid ? "border-error ring-1 ring-error" : "border-focus ring-1 ring-focus";
  else if (invalid) state = "border-error focus-within:ring-1 focus-within:ring-error";
  else if (forceState === "hover") state = "border-check focus-within:border-focus focus-within:ring-1 focus-within:ring-focus";
  else state = "border-control hover:not-focus-within:border-check focus-within:border-focus focus-within:ring-1 focus-within:ring-focus";
  return cx(base, "bg-surface text-fg shadow-e1", state);
}

type InputProps = Omit<ComponentProps<"input">, "prefix" | "size"> & {
  /** md is 32px, beside a medium button; lg, 40px with 16px text, is for the log-in and registration pages. */
  size?: "md" | "lg";
  prefix?: ReactNode;
  icon?: Icon;
  suffix?: ReactNode;
  mono?: boolean;
  /** Marks the value wrong. Inside a Field, its error does this. */
  invalid?: boolean;
  forceState?: ForcedState;
};

export function Input({ size = "md", prefix, icon: Icon, suffix, mono, invalid, forceState, disabled, className, id, ...props }: InputProps) {
  const lg = size === "lg";
  const field = useFieldControl();
  const bad = invalid ?? field?.invalid ?? false;
  return (
    <div className={cx(boxClass({ invalid: bad, disabled, forceState }), lg ? "flex h-10 items-center" : "flex h-8 items-center", className)}>
      {prefix && (
        <span className="flex h-full shrink-0 select-none items-center rounded-l-[5px] border-r border-control bg-page px-2.5 text-muted">
          {prefix}
        </span>
      )}
      {Icon && <Icon aria-hidden className="ml-2.5 size-4 shrink-0 text-muted" />}
      <input
        id={id ?? field?.id}
        disabled={disabled}
        aria-invalid={bad || undefined}
        aria-describedby={field?.describedBy}
        className={cx(
          "h-full min-w-0 flex-1 bg-transparent outline-none placeholder:text-subtle disabled:cursor-not-allowed",
          mono && "font-mono",
          lg && "text-base",
          Icon ? "pl-2" : lg ? "pl-3" : "pl-2.5",
          suffix ? "pr-2" : lg ? "pr-3" : "pr-2.5",
        )}
        {...props}
      />
      {suffix && <span className="shrink-0 select-none pr-2.5 text-muted">{suffix}</span>}
    </div>
  );
}
