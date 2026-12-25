import { Switch as BaseSwitch } from "@base-ui/react/switch";
import { useId, type ReactNode } from "react";
import { ChoiceLayout, forcedRing } from "./Checkbox";
import { cx } from "./cx";

type SwitchControlProps = {
  checked?: boolean;
  defaultChecked?: boolean;
  onCheckedChange?: (checked: boolean) => void;
  name?: string;
  disabled?: boolean;
  forceFocus?: boolean;
  "aria-labelledby": string;
  "aria-describedby"?: string;
};

export function SwitchControl({ onCheckedChange, forceFocus, ...props }: SwitchControlProps) {
  return (
    <BaseSwitch.Root
      {...props}
      onCheckedChange={onCheckedChange ? (next) => onCheckedChange(next) : undefined}
      className={cx(
        "focus-ring flex h-[18px] w-8 shrink-0 items-center rounded-full bg-check p-0.5 transition-[background-color] duration-100 ease-out data-checked:bg-primary data-disabled:opacity-45",
        forceFocus && forcedRing,
      )}
    >
      <BaseSwitch.Thumb className="size-3.5 rounded-full bg-on-primary shadow-e1 transition-transform duration-100 ease-out data-checked:translate-x-3.5" />
    </BaseSwitch.Root>
  );
}

type SwitchProps = Omit<SwitchControlProps, "aria-labelledby" | "aria-describedby"> & {
  label: ReactNode;
  hint?: ReactNode;
  className?: string;
};

export function Switch({ label, hint, className, ...control }: SwitchProps) {
  const id = useId();
  return (
    <ChoiceLayout
      label={label}
      labelId={`${id}-label`}
      hint={hint}
      hintId={`${id}-hint`}
      className={className}
      control={<SwitchControl {...control} aria-labelledby={`${id}-label`} aria-describedby={hint ? `${id}-hint` : undefined} />}
    />
  );
}
