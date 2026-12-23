import { Radio } from "@base-ui/react/radio";
import { RadioGroup } from "@base-ui/react/radio-group";
import type { ReactNode } from "react";
import { cx } from "./cx";

export type SegmentForcedState = "hover" | "focus";

export type SegmentedOption<T extends string> = {
  value: T;
  label: ReactNode;
  count?: number;
  forceState?: SegmentForcedState;
};

export const segmentTrack = "inline-flex h-8 shrink-0 items-center gap-0.5 rounded-md border border-line bg-inset p-0.5";

/**
 * Selection comes from data-checked, which Base UI sets.
 */
export function segmentClass(forceState?: SegmentForcedState) {
  return cx(
    "inline-flex h-6.5 cursor-default select-none items-center gap-1.5 rounded px-2.5 text-ui whitespace-nowrap transition-[color,background-color,box-shadow] duration-100 ease-out",
    "focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-focus",
    forceState === "hover" ? "text-fg" : "text-muted hover:text-fg",
    "data-checked:bg-surface data-checked:font-medium data-checked:text-fg data-checked:shadow-e1",
    "data-disabled:cursor-not-allowed data-disabled:opacity-45",
    forceState === "focus" && "outline-2 outline-offset-0 outline-focus",
  );
}

type SegmentedProps<T extends string> = {
  options: SegmentedOption<T>[];
  value?: T;
  defaultValue?: T;
  onValueChange?: (value: T) => void;
  "aria-label": string;
  className?: string;
};

export function Segmented<T extends string>({ options, value, defaultValue, onValueChange, className, ...props }: SegmentedProps<T>) {
  return (
    <RadioGroup
      value={value}
      defaultValue={defaultValue}
      onValueChange={onValueChange && ((v) => onValueChange(v as T))}
      className={cx(segmentTrack, className)}
      {...props}
    >
      {options.map((o) => (
        <Radio.Root key={o.value} value={o.value} className={segmentClass(o.forceState)}>
          {o.label}
          {o.count !== undefined && <span className="font-normal text-muted tabular-nums">{o.count}</span>}
        </Radio.Root>
      ))}
    </RadioGroup>
  );
}
