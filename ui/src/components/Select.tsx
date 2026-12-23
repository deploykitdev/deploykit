import { Select as BaseSelect } from "@base-ui/react/select";
import { useId, type ReactNode, type RefObject } from "react";
import { cx } from "./cx";
import { useFieldControl } from "./Field";
import { floatingMotion, floatingSurface } from "./floating";
import { ExpandIcon, SelectedIcon } from "./icons";
import { boxClass, type ForcedState } from "./Input";

export type SelectOption = { value: string; label: ReactNode; disabled?: boolean; /** One muted line under the label, in the menu only. */ hint?: ReactNode };

type SelectProps = {
  options: SelectOption[];
  value?: string | null;
  defaultValue?: string | null;
  onValueChange?: (value: string | null) => void;
  placeholder?: ReactNode;
  prefix?: ReactNode;
  name?: string;
  id?: string;
  required?: boolean;
  disabled?: boolean;
  /** Marks the value wrong. Inside a Field, its error does this. */
  invalid?: boolean;
  /** The name when there is neither a Field nor a prefix. */
  "aria-label"?: string;
  open?: boolean;
  /** Where the popup is mounted; the body by default. */
  container?: HTMLElement | RefObject<HTMLElement | null> | null;
  forceState?: ForcedState;
  className?: string;
};

export function Select({
  options,
  value,
  defaultValue,
  onValueChange,
  placeholder,
  prefix,
  name,
  id,
  required,
  disabled,
  invalid,
  "aria-label": ariaLabel,
  open,
  container,
  forceState,
  className,
}: SelectProps) {
  const field = useFieldControl();
  const prefixId = useId();
  const bad = invalid ?? field?.invalid ?? false;
  return (
    <BaseSelect.Root
      items={options}
      value={value}
      defaultValue={defaultValue}
      onValueChange={onValueChange}
      name={name}
      required={required}
      disabled={disabled}
      open={open}
      modal={false}
    >
      <BaseSelect.Trigger
        id={id ?? field?.id}
        aria-label={ariaLabel}
        aria-labelledby={field?.labelId ?? (prefix ? prefixId : undefined)}
        aria-describedby={field?.describedBy}
        aria-invalid={bad || undefined}
        className={(state) =>
          cx(
            boxClass({ invalid: bad, disabled, forceState: state.open ? "focus" : forceState }),
            "h-8 items-center gap-1.5 pr-2 pl-2.5 text-left outline-none select-none",
            // Full width unless the caller gives a width of its own.
            prefix ? "inline-flex" : cx("flex", !/(^|\s)w-/.test(className ?? "") && "w-full"),
            className,
          )
        }
      >
        {prefix && (
          <span id={prefixId} className="shrink-0 text-muted">
            {prefix}
          </span>
        )}
        <BaseSelect.Value placeholder={placeholder} className="min-w-0 flex-1 truncate data-placeholder:text-subtle" />
        <BaseSelect.Icon className="flex shrink-0">
          <ExpandIcon aria-hidden className="size-4 text-muted" />
        </BaseSelect.Icon>
      </BaseSelect.Trigger>
      <BaseSelect.Portal container={container}>
        <BaseSelect.Positioner alignItemWithTrigger={false} sideOffset={4} align="start" className="z-50 outline-none">
          <BaseSelect.Popup
            className={cx(
              floatingSurface,
              floatingMotion,
              "max-h-[var(--available-height)] min-w-[var(--anchor-width)] overflow-y-auto p-1",
            )}
          >
            <BaseSelect.List>
              {options.map((option) => (
                <BaseSelect.Item
                  key={option.value}
                  value={option.value}
                  disabled={option.disabled}
                  className={cx("flex cursor-default select-none items-center gap-2 rounded px-1.5 text-ui outline-none data-disabled:text-subtle data-highlighted:bg-float-hover", option.hint ? "h-12" : "h-8")}
                >
                  <span className="min-w-0 flex-1">
                    <BaseSelect.ItemText className="block truncate">{option.label}</BaseSelect.ItemText>
                    {option.hint && <span className="block truncate text-xs text-muted">{option.hint}</span>}
                  </span>
                  <BaseSelect.ItemIndicator className="flex shrink-0">
                    <SelectedIcon aria-hidden className="size-4" />
                  </BaseSelect.ItemIndicator>
                </BaseSelect.Item>
              ))}
            </BaseSelect.List>
          </BaseSelect.Popup>
        </BaseSelect.Positioner>
      </BaseSelect.Portal>
    </BaseSelect.Root>
  );
}
