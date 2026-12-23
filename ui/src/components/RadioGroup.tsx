import { Radio as BaseRadio } from "@base-ui/react/radio";
import { RadioGroup as BaseRadioGroup } from "@base-ui/react/radio-group";
import { useId, type ReactNode } from "react";
import { ChoiceLayout, forcedRing } from "./Checkbox";
import { cx } from "./cx";

type RadioGroupProps = {
  label: ReactNode;
  value?: string;
  defaultValue?: string;
  onValueChange?: (value: string) => void;
  name?: string;
  disabled?: boolean;
  className?: string;
  children: ReactNode;
};

export function RadioGroup({ label, value, defaultValue, onValueChange, name, disabled, className, children }: RadioGroupProps) {
  const labelId = useId();
  return (
    <div className={cx("flex flex-col gap-2", className)}>
      <div id={labelId} className="text-ui font-medium">
        {label}
      </div>
      <BaseRadioGroup
        aria-labelledby={labelId}
        value={value}
        defaultValue={defaultValue}
        onValueChange={onValueChange ? (next) => onValueChange(next as string) : undefined}
        name={name}
        disabled={disabled}
        className="flex flex-col gap-3"
      >
        {children}
      </BaseRadioGroup>
    </div>
  );
}

type RadioProps = {
  value: string;
  label: ReactNode;
  hint?: ReactNode;
  disabled?: boolean;
  forceFocus?: boolean;
};

export function RadioMark() {
  return (
    <span
      aria-hidden
      className="flex size-4 shrink-0 items-center justify-center rounded-full border border-check bg-surface transition-[background-color,border-color] duration-100 ease-out group-data-checked:border-primary group-data-checked:bg-primary group-data-disabled:opacity-45"
    >
      <span className="hidden size-1.5 rounded-full bg-on-primary group-data-checked:block" />
    </span>
  );
}

export function Radio({ value, label, hint, disabled, forceFocus }: RadioProps) {
  const id = useId();
  return (
    <ChoiceLayout
      label={label}
      labelId={`${id}-label`}
      hint={hint}
      hintId={`${id}-hint`}
      control={
        <BaseRadio.Root
          value={value}
          disabled={disabled}
          aria-labelledby={`${id}-label`}
          aria-describedby={hint ? `${id}-hint` : undefined}
          className={cx(
            "focus-ring flex size-4 shrink-0 items-center justify-center rounded-full border border-check bg-surface transition-[background-color,border-color] duration-100 ease-out data-checked:border-primary data-checked:bg-primary data-disabled:opacity-45",
            forceFocus && forcedRing,
          )}
        >
          <BaseRadio.Indicator className="size-1.5 rounded-full bg-on-primary" />
        </BaseRadio.Root>
      }
    />
  );
}
