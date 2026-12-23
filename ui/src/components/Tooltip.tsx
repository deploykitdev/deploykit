import { Tooltip as BaseTooltip } from "@base-ui/react/tooltip";
import type { ReactElement, ReactNode, RefObject } from "react";
import { cx } from "./cx";
import { floatingMotion } from "./floating";

type TooltipProps = {
  content: ReactNode;
  /** The element it describes; it must take a ref and spread props. */
  children: ReactElement;
  side?: "top" | "bottom" | "left" | "right";
  align?: "start" | "center" | "end";
  open?: boolean;
  /** Where the popup is mounted; the body by default. */
  container?: HTMLElement | RefObject<HTMLElement | null> | null;
  className?: string;
};

export function Tooltip({ content, children, side = "top", align = "center", open, container, className }: TooltipProps) {
  return (
    <BaseTooltip.Root open={open}>
      <BaseTooltip.Trigger render={children} />
      <BaseTooltip.Portal container={container}>
        <BaseTooltip.Positioner side={side} align={align} sideOffset={6} className="z-50">
          <BaseTooltip.Popup
            className={cx(
              "max-w-80 rounded-md bg-fg px-2 py-1 text-xs text-surface shadow-e2",
              floatingMotion,
              className,
            )}
          >
            {content}
          </BaseTooltip.Popup>
        </BaseTooltip.Positioner>
      </BaseTooltip.Portal>
    </BaseTooltip.Root>
  );
}

export function TooltipProvider({ children }: { children: ReactNode }) {
  return (
    <BaseTooltip.Provider delay={500} closeDelay={0}>
      {children}
    </BaseTooltip.Provider>
  );
}
