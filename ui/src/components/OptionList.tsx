import { Checkbox as BaseCheckbox } from "@base-ui/react/checkbox";
import { useId, useState, type ReactNode } from "react";
import { cx } from "./cx";
import { SelectedIcon } from "./icons";

export type OptionItem = {
  value: string;
  label: ReactNode;
  mono?: boolean;
  detail?: ReactNode;
  disabled?: boolean;
  /** Why it can't be picked; it takes the detail's place. */
  reason?: ReactNode;
};

type OptionListProps = {
  label: ReactNode;
  options: OptionItem[];
  value?: string[];
  defaultValue?: string[];
  onValueChange?: (value: string[]) => void;
  /** Submits each checked value under this name. */
  name?: string;
  className?: string;
};

export function OptionList({ label, options, value, defaultValue = [], onValueChange, name, className }: OptionListProps) {
  const id = useId();
  const [own, setOwn] = useState(defaultValue);
  const checked = value ?? own;

  function toggle(option: string, on: boolean) {
    const next = on ? [...checked, option] : checked.filter((v) => v !== option);
    if (value === undefined) setOwn(next);
    onValueChange?.(next);
  }

  return (
    <div className={cx("flex flex-col gap-1.5", className)}>
      <div id={`${id}-label`} className="text-ui font-medium">
        {label}
      </div>
      <div role="group" aria-labelledby={`${id}-label`} className="overflow-hidden rounded-md border border-line bg-surface">
        {options.map((option, i) => {
          const side = option.reason ?? option.detail;
          const sideId = side ? `${id}-${i}-side` : undefined;
          return (
            <label
              key={option.value}
              className={cx(
                "flex h-10 items-center gap-2.5 border-b border-line px-3 text-ui transition-colors duration-100 ease-out last:border-b-0",
                "has-[[data-checked]]:bg-hover has-[[data-disabled]]:cursor-not-allowed [&:not(:has([data-checked],[data-disabled])):hover]:bg-row-hover",
                !option.disabled && "cursor-pointer",
              )}
            >
              <BaseCheckbox.Root
                checked={checked.includes(option.value)}
                onCheckedChange={(on) => toggle(option.value, on)}
                name={name}
                value={option.value}
                disabled={option.disabled}
                aria-describedby={sideId}
                className="focus-ring flex size-4 shrink-0 items-center justify-center rounded border border-check bg-surface text-on-primary transition-[background-color,border-color] duration-100 ease-out data-checked:border-primary data-checked:bg-primary data-disabled:opacity-45"
              >
                <BaseCheckbox.Indicator className="flex">
                  <SelectedIcon aria-hidden className="size-3.5" />
                </BaseCheckbox.Indicator>
              </BaseCheckbox.Root>
              <span className={cx("min-w-0 flex-1 truncate", option.mono && "font-mono", option.disabled ? "text-subtle" : "text-fg")}>{option.label}</span>
              {side && (
                <span id={sideId} className="shrink-0 truncate text-xs text-muted">
                  {side}
                </span>
              )}
            </label>
          );
        })}
      </div>
    </div>
  );
}
