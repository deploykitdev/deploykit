import { Popover } from "@base-ui/react/popover";
import { AttentionList, type AttentionItem } from "./AttentionList";
import { cx } from "./cx";
import { floatingMotion, floatingSurface } from "./floating";
import { ExpandIcon } from "./icons";
import { StatusLabel, type StatusKind } from "./StatusLabel";

export function ProblemsStatus({
  kind,
  label,
  items,
  now,
  defaultOpen,
}: {
  kind: StatusKind;
  label: string;
  items: AttentionItem[];
  now?: Date;
  defaultOpen?: boolean;
}) {
  if (items.length === 0) return <StatusLabel kind={kind}>{label}</StatusLabel>;
  return (
    <Popover.Root defaultOpen={defaultOpen}>
      <Popover.Trigger
        className={cx(
          "focus-ring -mx-1.5 inline-flex h-7 items-center gap-1.5 rounded-md px-1.5 transition-colors duration-100 ease-out hover:bg-hover",
          "data-popup-open:bg-hover",
        )}
      >
        <StatusLabel kind={kind}>{label}</StatusLabel>
        <span className="text-ui text-muted">
          · {items.length} {items.length === 1 ? "problem" : "problems"}
        </span>
        <ExpandIcon aria-hidden className="size-3.5 text-muted" />
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Positioner side="bottom" align="start" sideOffset={6} className="z-50">
          <Popover.Popup initialFocus={false} className={cx(floatingSurface, floatingMotion, "w-[560px] overflow-hidden")}>
            <Popover.Title className="sr-only">Open problems</Popover.Title>
            <AttentionList items={items} now={now} floating />
          </Popover.Popup>
        </Popover.Positioner>
      </Popover.Portal>
    </Popover.Root>
  );
}
