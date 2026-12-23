import { useEffect, useRef, useState, type ComponentProps, type MouseEvent, type ReactNode } from "react";
import { cx } from "./cx";
import { RunningIcon, type Icon } from "./icons";
import { Tooltip } from "./Tooltip";

export type ButtonVariant = "primary" | "secondary" | "ghost" | "danger" | "destructive";
export type ButtonSize = "sm" | "md" | "lg" | "xl";

const base =
  "focus-ring inline-flex shrink-0 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border transition-[color,background-color,border-color,box-shadow] duration-100 ease-out disabled:cursor-not-allowed disabled:opacity-45 disabled:shadow-none [&_svg]:size-4 [&_svg]:shrink-0";

const sizes: Record<ButtonSize, string> = {
  sm: "h-7 px-2.5 text-ui font-normal",
  md: "h-8 px-3 text-ui font-medium",
  lg: "h-9 px-3.5 text-sm font-medium",
  xl: "h-10 px-4 text-base font-medium",
};

const variants: Record<ButtonVariant, string> = {
  primary:
    "border-primary bg-primary text-on-primary shadow-e1 enabled:hover:border-primary-hover enabled:hover:bg-primary-hover enabled:active:border-primary-active enabled:active:bg-primary-active enabled:active:shadow-[inset_0_1px_2px_rgb(0_0_0/0.35)]",
  secondary:
    "border-control bg-surface text-fg shadow-e1 enabled:hover:bg-hover enabled:active:bg-hover-active enabled:active:shadow-[inset_0_1px_2px_rgb(0_0_0/0.12)] [&_svg]:text-muted",
  ghost:
    "border-transparent bg-transparent text-muted enabled:hover:bg-hover enabled:hover:text-fg enabled:active:bg-hover-active enabled:active:text-fg enabled:active:shadow-[inset_0_1px_2px_rgb(0_0_0/0.12)]",
  danger:
    "border-control bg-surface text-error shadow-e1 enabled:hover:bg-hover enabled:hover:text-error-fg enabled:active:bg-hover-active enabled:active:text-error-fg enabled:active:shadow-[inset_0_1px_2px_rgb(0_0_0/0.12)]",
  destructive:
    "border-destructive bg-destructive text-on-destructive shadow-e1 enabled:hover:border-destructive-hover enabled:hover:bg-destructive-hover enabled:active:border-transparent enabled:active:bg-destructive-active enabled:active:shadow-[inset_0_1px_3px_rgb(0_0_0/0.3)]",
};

const onFloat = "border-float-control bg-transparent shadow-none enabled:hover:bg-float-hover";

export type ButtonStyle = {
  variant?: ButtonVariant;
  size?: ButtonSize;
  floating?: boolean;
};

export function buttonClass({ variant = "secondary", size = "md", floating }: ButtonStyle = {}) {
  return cx(base, sizes[size], variants[variant], floating && variant === "secondary" && onFloat);
}

type ButtonProps = ComponentProps<"button"> &
  ButtonStyle & {
    icon?: Icon;
    /** Running: clicks are ignored at once; the spinner and busyLabel show once it has run for busyDelay. */
    busy?: boolean;
    busyLabel?: ReactNode;
  };

/** How long an action runs before the button looks busy, and how long the look then stays, in ms. */
const busyDelay = 150;
const busyMin = 400;

/**
 * An action that answers within busyDelay never shows the look, which would
 * flash and jump the button's width; once shown it stays busyMin, for the same
 * reason. A button busy from its first render looks it at once.
 */
function useBusyLook(busy: boolean): boolean {
  const [shown, setShown] = useState(busy);
  const since = useRef(0);
  useEffect(() => {
    if (busy === shown) return;
    const wait = busy ? busyDelay : Math.max(0, busyMin - (performance.now() - since.current));
    const timer = setTimeout(() => {
      if (busy) since.current = performance.now();
      setShown(busy);
    }, wait);
    return () => clearTimeout(timer);
  }, [busy, shown]);
  return shown;
}

export function Button({ variant, size, floating, icon: Icon, busy = false, busyLabel, className, children, onClick, type = "button", ...props }: ButtonProps) {
  const looksBusy = useBusyLook(busy);
  function click(e: MouseEvent<HTMLButtonElement>) {
    if (busy || looksBusy) {
      e.preventDefault();
      return;
    }
    onClick?.(e);
  }
  return (
    <button
      type={type}
      aria-busy={busy || undefined}
      onClick={click}
      className={cx(buttonClass({ variant, size, floating }), looksBusy && "cursor-progress", className)}
      {...props}
    >
      {looksBusy ? <RunningIcon className="animate-spin" aria-hidden /> : Icon && <Icon aria-hidden />}
      {looksBusy && busyLabel !== undefined ? busyLabel : children}
    </button>
  );
}

type IconButtonProps = Omit<ComponentProps<"button">, "children"> & {
  icon: Icon;
  /** What the button does; it becomes the aria-label and the tooltip. */
  label: string;
  variant?: "secondary" | "ghost";
  /** md is 32px; sm, 28px, is for table rows. */
  size?: "sm" | "md";
};

export function IconButton({ icon: Icon, label, variant = "ghost", size = "md", className, type = "button", ...props }: IconButtonProps) {
  return (
    <Tooltip content={label}>
      <button
        type={type}
        aria-label={label}
        className={cx(
          base,
          variants[variant],
          variant === "ghost" && "[&_svg]:text-muted enabled:hover:[&_svg]:text-fg",
          size === "md" ? "size-8" : "size-7",
          className,
        )}
        {...props}
      >
        <Icon aria-hidden />
      </button>
    </Tooltip>
  );
}
