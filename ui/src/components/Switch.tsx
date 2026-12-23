import { Switch as BaseSwitch } from "@base-ui/react/switch";
import { useId, type ReactNode } from "react";
import { ChoiceLayout, forcedRing } from "./Checkbox";
import { cx } from "./cx";

type SwitchProps = {
  label: ReactNode;
  hint?: ReactNode;
  checked?: boolean;
  defaultChecked?: boolean;
  onCheckedChange?: (checked: boolean) => void;
  name?: string;
  disabled?: boolean;
  forceFocus?: boolean;
  className?: string;
};

export function Switch({ label, hint, checked, defaultChecked, onCheckedChange, name, disabled, forceFocus, className }: SwitchProps) {
  const id = useId();
  return (
    <ChoiceLayout
      label={label}
      labelId={`${id}-label`}
      hint={hint}
      hintId={`${id}-hint`}
      className={className}
      control={
        <BaseSwitch.Root
          checked={checked}
          defaultChecked={defaultChecked}
          onCheckedChange={onCheckedChange ? (next) => onCheckedChange(next) : undefined}
          name={name}
          disabled={disabled}
          aria-labelledby={`${id}-label`}
          aria-describedby={hint ? `${id}-hint` : undefined}
          className={cx(
            "focus-ring flex h-[18px] w-8 shrink-0 items-center rounded-full bg-check p-0.5 transition-[background-color] duration-100 ease-out data-checked:bg-primary data-disabled:opacity-45",
            forceFocus && forcedRing,
          )}
        >
          <BaseSwitch.Thumb className="size-3.5 rounded-full bg-on-primary shadow-e1 transition-transform duration-100 ease-out data-checked:translate-x-3.5" />
        </BaseSwitch.Root>
      }
    />
  );
}
