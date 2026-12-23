import { Collapsible } from "@base-ui/react/collapsible";
import type { ReactNode } from "react";
import { cx } from "./cx";
import { OpenIcon } from "./icons";

type DisclosureProps = {
  label: ReactNode;
  open?: boolean;
  defaultOpen?: boolean;
  onOpenChange?: (open: boolean) => void;
  className?: string;
  children: ReactNode;
};

export function Disclosure({ label, open, defaultOpen, onOpenChange, className, children }: DisclosureProps) {
  return (
    <Collapsible.Root open={open} defaultOpen={defaultOpen} onOpenChange={onOpenChange && ((next) => onOpenChange(next))} className={cx("flex flex-col", className)}>
      <Collapsible.Trigger className="group focus-ring -mx-1 inline-flex h-8 cursor-pointer items-center gap-1.5 self-start rounded px-1 text-ui font-medium text-fg">
        <OpenIcon aria-hidden className="size-3.5 text-muted transition-transform duration-100 ease-out group-data-panel-open:rotate-90 motion-reduce:transition-none" />
        {label}
      </Collapsible.Trigger>
      <Collapsible.Panel keepMounted className="flex flex-col gap-4 pt-4 data-closed:hidden">
        {children}
      </Collapsible.Panel>
    </Collapsible.Root>
  );
}
