import { Radio as BaseRadio } from "@base-ui/react/radio";
import { RadioGroup as BaseRadioGroup } from "@base-ui/react/radio-group";
import { useId, type ReactNode } from "react";
import { forcedRing } from "./Checkbox";
import { cx } from "./cx";
import { RadioMark } from "./RadioGroup";

type ChoiceCardGroupProps = {
  label: ReactNode;
  hideLabel?: boolean;
  value?: string;
  defaultValue?: string;
  onValueChange?: (value: string) => void;
  name?: string;
  disabled?: boolean;
  className?: string;
  children: ReactNode;
};

export function ChoiceCardGroup({ label, hideLabel, value, defaultValue, onValueChange, name, disabled, className, children }: ChoiceCardGroupProps) {
  const labelId = useId();
  return (
    <div className={cx("flex flex-col gap-1.5", className)}>
      <div id={labelId} className={hideLabel ? "sr-only" : "text-ui font-medium"}>
        {label}
      </div>
      <BaseRadioGroup
        aria-labelledby={labelId}
        value={value}
        defaultValue={defaultValue}
        onValueChange={onValueChange ? (next) => onValueChange(next as string) : undefined}
        name={name}
        disabled={disabled}
        className="grid grid-cols-[repeat(auto-fit,minmax(200px,1fr))] gap-3"
      >
        {children}
      </BaseRadioGroup>
    </div>
  );
}

type ChoiceCardProps = {
  value: string;
  title: ReactNode;
  description: ReactNode;
  disabled?: boolean;
  forceHover?: boolean;
  forceFocus?: boolean;
} & ({ fact?: ReactNode; media?: never } | { media: ReactNode; fact?: never });

export function ChoiceCard({ value, title, description, fact, media, disabled, forceHover, forceFocus }: ChoiceCardProps) {
  const id = useId();
  return (
    <BaseRadio.Root
      value={value}
      disabled={disabled}
      aria-labelledby={`${id}-title`}
      aria-describedby={`${id}-description${fact ? ` ${id}-fact` : ""}`}
      className={cx(
        // 1px border plus a 1px inset ring makes the 2px ink border without
        // moving the content.
        "group focus-ring flex cursor-pointer rounded-lg border bg-surface p-4 text-left shadow-e1 transition-[border-color,box-shadow] duration-100 ease-out",
        media ? "items-center gap-3" : "flex-col",
        "data-checked:border-fg data-checked:inset-ring-1 data-checked:inset-ring-fg",
        "data-disabled:cursor-not-allowed data-disabled:shadow-none",
        forceHover ? "border-check" : "border-line data-unchecked:not-data-disabled:hover:border-check",
        forceFocus && forcedRing,
      )}
    >
      {media ? (
        <>
          <RadioMark />
          {media}
          <span className="flex min-w-0 flex-1 flex-col gap-0.5">
            <span id={`${id}-title`} className="truncate text-ui font-medium text-fg group-data-disabled:text-subtle">
              {title}
            </span>
            <span id={`${id}-description`} className="truncate text-ui text-muted">
              {description}
            </span>
          </span>
        </>
      ) : (
        <>
          <span className="flex items-center gap-2">
            <RadioMark />
            <span id={`${id}-title`} className="text-ui font-medium text-fg group-data-disabled:text-subtle">
              {title}
            </span>
          </span>
          <span id={`${id}-description`} className="mt-1 pl-6 text-ui text-muted">
            {description}
          </span>
          {fact && (
            <span id={`${id}-fact`} className="mt-3 pl-6 text-xs text-fg group-data-disabled:text-subtle">
              {fact}
            </span>
          )}
        </>
      )}
    </BaseRadio.Root>
  );
}
