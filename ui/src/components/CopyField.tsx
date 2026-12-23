import { useEffect, useRef, useState, type ComponentProps } from "react";
import { cx } from "./cx";
import { useFieldControl } from "./Field";
import { CopyIcon, HealthyIcon } from "./icons";
import { Tooltip } from "./Tooltip";

type CopyButtonProps = {
  value: string;
  /** What it copies, as its name and tooltip: "Copy deploy hook". */
  label?: string;
  /** Called when the clipboard refuses, as it does on plain HTTP. */
  onFail?: () => void;
  forceCopied?: boolean;
  className?: string;
};

export function CopyButton({ value, label = "Copy", onFail, forceCopied, className }: CopyButtonProps) {
  const [copied, setCopied] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  // The tooltip is held open by "Copied", and a held tooltip ignores the
  // pointer, so the button shows its name on hover and focus itself.
  const [named, setNamed] = useState(false);
  const hover = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(
    () => () => {
      clearTimeout(timer.current);
      clearTimeout(hover.current);
    },
    [],
  );
  function unname() {
    clearTimeout(hover.current);
    setNamed(false);
  }

  async function copy() {
    try {
      await navigator.clipboard.writeText(value);
    } catch {
      onFail?.();
      return;
    }
    clearTimeout(timer.current);
    setCopied(true);
    timer.current = setTimeout(() => setCopied(false), 2000);
  }

  const shown = copied || Boolean(forceCopied);
  return (
    <>
      <Tooltip content={shown ? "Copied" : label} open={shown || named}>
        <button
          type="button"
          aria-label={label}
          onClick={copy}
          onPointerEnter={() => {
            clearTimeout(hover.current);
            hover.current = setTimeout(() => setNamed(true), 500);
          }}
          onPointerLeave={unname}
          onFocus={(e) => e.currentTarget.matches(":focus-visible") && setNamed(true)}
          onBlur={unname}
          className={cx(
            "focus-ring inline-flex size-6 shrink-0 items-center justify-center rounded text-muted transition-[color,background-color] duration-100 ease-out hover:bg-hover hover:text-fg active:bg-hover-active",
            className,
          )}
        >
          {shown ? <HealthyIcon aria-hidden className="size-3.5 text-success" /> : <CopyIcon aria-hidden className="size-3.5" />}
        </button>
      </Tooltip>
      <span role="status" className="sr-only">
        {shown ? "Copied" : ""}
      </span>
    </>
  );
}

type CopyFieldProps = Omit<ComponentProps<"input">, "value" | "defaultValue" | "readOnly"> & {
  value: string;
  /** What it copies, as the button's name: "Copy deploy hook". */
  copyLabel?: string;
  forceCopied?: boolean;
};

export function CopyField({ value, copyLabel, forceCopied, className, id, ...props }: CopyFieldProps) {
  const field = useFieldControl();
  const input = useRef<HTMLInputElement>(null);
  return (
    // Focus shows on the box only while the value has it, not the copy button.
    <div
      className={cx(
        "flex h-8 items-center gap-1 rounded-md border border-control bg-surface pr-1 text-ui text-fg shadow-e1 transition-[border-color,box-shadow] duration-100 ease-out hover:not-has-[input:focus]:border-check has-[input:focus]:border-focus has-[input:focus]:ring-1 has-[input:focus]:ring-focus",
        className,
      )}
    >
      <input
        ref={input}
        id={id ?? field?.id}
        aria-describedby={field?.describedBy}
        value={value}
        readOnly
        onFocus={(e) => e.currentTarget.select()}
        className="h-full min-w-0 flex-1 truncate bg-transparent pl-2.5 font-mono text-xs outline-none"
        {...props}
      />
      <CopyButton value={value} label={copyLabel} forceCopied={forceCopied} onFail={() => input.current?.select()} />
    </div>
  );
}
