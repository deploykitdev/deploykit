import { Checkbox as BaseCheckbox } from "@base-ui/react/checkbox";
import { useId, type ReactNode } from "react";
import { cx } from "./cx";
import { SelectedIcon } from "./icons";

export function ChoiceLayout({
  control,
  label,
  labelId,
  hint,
  hintId,
  className,
}: {
  control: ReactNode;
  label: ReactNode;
  labelId: string;
  hint?: ReactNode;
  hintId: string;
  className?: string;
}) {
  return (
    <div className={cx("grid grid-cols-[auto_1fr] items-start gap-x-2", className)}>
      {/* display: contents keeps the label clickable without making the hint part of its name. */}
      <label className="group/choice contents cursor-pointer has-[[data-disabled]]:cursor-not-allowed">
        <span className="flex h-5 items-center">{control}</span>
        <span id={labelId} className="text-ui text-fg group-has-[[data-disabled]]/choice:text-subtle">
          {label}
        </span>
      </label>
      {hint && (
        <p id={hintId} className="col-start-2 text-xs text-muted">
          {hint}
        </p>
      )}
    </div>
  );
}

export const forcedRing = "outline-2 outline-offset-2 outline-focus";

type CheckboxProps = {
  label: ReactNode;
  hint?: ReactNode;
  checked?: boolean;
  defaultChecked?: boolean;
  onCheckedChange?: (checked: boolean) => void;
  name?: string;
  value?: string;
  disabled?: boolean;
  forceFocus?: boolean;
  className?: string;
};

export function Checkbox({ label, hint, checked, defaultChecked, onCheckedChange, name, value, disabled, forceFocus, className }: CheckboxProps) {
  const id = useId();
  return (
    <ChoiceLayout
      label={label}
      labelId={`${id}-label`}
      hint={hint}
      hintId={`${id}-hint`}
      className={className}
      control={
        <BaseCheckbox.Root
          checked={checked}
          defaultChecked={defaultChecked}
          onCheckedChange={onCheckedChange ? (next) => onCheckedChange(next) : undefined}
          name={name}
          value={value}
          disabled={disabled}
          aria-labelledby={`${id}-label`}
          aria-describedby={hint ? `${id}-hint` : undefined}
          className={cx(
            "focus-ring flex size-4 shrink-0 items-center justify-center rounded border border-check bg-surface text-on-primary transition-[background-color,border-color] duration-100 ease-out data-checked:border-primary data-checked:bg-primary data-disabled:opacity-45",
            forceFocus && forcedRing,
          )}
        >
          <BaseCheckbox.Indicator className="flex">
            <SelectedIcon aria-hidden className="size-3.5" />
          </BaseCheckbox.Indicator>
        </BaseCheckbox.Root>
      }
    />
  );
}
