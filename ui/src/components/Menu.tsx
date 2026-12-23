import { Menu as BaseMenu } from "@base-ui/react/menu";
import type { KeyboardEvent, ReactElement, ReactNode, RefObject } from "react";
import { Link as RouterLink } from "react-router";
import { cx } from "./cx";
import { floatingMotion, floatingSurface } from "./floating";
import { SearchIcon, SelectedIcon, type Icon } from "./icons";
import { Kbd } from "./Kbd";

type MenuProps = {
  children: ReactNode;
  open?: boolean;
  defaultOpen?: boolean;
  onOpenChange?: (open: boolean) => void;
  modal?: boolean;
  /** Adds a search field: put a MenuSearch first and the items in a MenuList. */
  filterable?: boolean;
};

export function Menu({ children, open, defaultOpen, onOpenChange, modal, filterable }: MenuProps) {
  const root = (
    <BaseMenu.Root open={open} defaultOpen={defaultOpen} onOpenChange={onOpenChange && ((o) => onOpenChange(o))} modal={modal}>
      {children}
    </BaseMenu.Root>
  );
  return filterable ? <BaseMenu.FilterProvider autoHighlight>{root}</BaseMenu.FilterProvider> : root;
}

/**
 * Pass the button it draws as `render`, such as an IconButton for ⋯ or a
 * Button; that button must spread its props.
 */
export function MenuTrigger({ render, className }: { render: ReactElement; className?: string }) {
  return <BaseMenu.Trigger render={render} className={className} />;
}

type MenuPopupProps = {
  children: ReactNode;
  side?: "top" | "bottom" | "left" | "right";
  align?: "start" | "center" | "end";
  /** Where the popup is mounted; the body by default. */
  container?: HTMLElement | RefObject<HTMLElement | null> | null;
  "aria-label"?: string;
  className?: string;
};

/**
 * Items with a `shortcut` run when their key is pressed while it is open.
 */
export function MenuPopup({ children, side = "bottom", align = "start", container, className, ...props }: MenuPopupProps) {
  return (
    <BaseMenu.Portal container={container}>
      <BaseMenu.Positioner side={side} align={align} sideOffset={4} collisionPadding={8} className="z-50 outline-none">
        <BaseMenu.Popup
          onKeyDown={runShortcut}
          className={cx(floatingSurface, floatingMotion, "min-w-48 p-1", className)}
          {...props}
        >
          {children}
        </BaseMenu.Popup>
      </BaseMenu.Positioner>
    </BaseMenu.Portal>
  );
}

// runShortcut clicks the item whose single-key shortcut was pressed, before
// the menu's own typeahead can take the key.
function runShortcut(e: KeyboardEvent<HTMLDivElement> & { preventBaseUIHandler?: () => void }) {
  if (e.metaKey || e.ctrlKey || e.altKey || e.key.length !== 1) return;
  const key = e.key.toLowerCase();
  const item = [...e.currentTarget.querySelectorAll<HTMLElement>("[data-shortcut]")].find(
    (el) => el.dataset.shortcut === key && !el.hasAttribute("data-disabled"),
  );
  if (!item) return;
  e.preventDefault();
  e.preventBaseUIHandler?.();
  item.click();
}

const itemBase =
  "group flex min-h-8 cursor-default select-none items-center gap-2 rounded px-2 text-ui outline-none data-highlighted:bg-float-hover [&>svg]:size-4 [&>svg]:shrink-0";

type ItemLook = {
  icon?: Icon;
  /** A single key that runs this item while the menu is open; give it to the two or three most frequent. */
  shortcut?: string;
  destructive?: boolean;
  selected?: boolean;
};

function itemClass({ destructive, disabled }: { destructive?: boolean; disabled?: boolean }) {
  if (disabled) return "text-subtle [&>svg]:text-subtle";
  if (destructive) return "text-error data-highlighted:text-error-fg [&>svg]:text-current";
  return "text-fg [&>svg]:text-muted data-highlighted:[&>svg]:text-muted-float";
}

function ItemContent({ icon: Icon, shortcut, selected, reason, children }: ItemLook & { reason?: ReactNode; children: ReactNode }) {
  return (
    <>
      {Icon && <Icon aria-hidden />}
      <span className="flex min-w-0 flex-1 flex-col py-1.5">
        <span className="truncate">{children}</span>
        {reason && <span className="text-xs text-muted group-data-highlighted:text-muted-float">{reason}</span>}
      </span>
      {selected && (
        <>
          <SelectedIcon aria-hidden className="text-fg" />
          <span className="sr-only">(current)</span>
        </>
      )}
      {shortcut && (
        <Kbd aria-hidden className="ml-4 border-float-line!">
          {shortcut.toUpperCase()}
        </Kbd>
      )}
    </>
  );
}

type MenuItemProps = ItemLook & {
  children: ReactNode;
  onClick?: () => void;
  disabled?: boolean;
  reason?: ReactNode;
  closeOnClick?: boolean;
  className?: string;
};

export function MenuItem({ icon, shortcut, destructive, selected, disabled, reason, onClick, closeOnClick, className, children, ...props }: MenuItemProps) {
  return (
    <BaseMenu.Item
      onClick={onClick}
      disabled={disabled}
      closeOnClick={closeOnClick}
      data-shortcut={shortcut?.toLowerCase()}
      aria-keyshortcuts={shortcut}
      className={cx(itemBase, itemClass({ destructive, disabled }), className)}
      {...props}
    >
      <ItemContent icon={icon} shortcut={shortcut} selected={selected} reason={disabled ? reason : undefined}>
        {children}
      </ItemContent>
    </BaseMenu.Item>
  );
}

type MenuLinkItemProps = Omit<ItemLook, "destructive"> & { to: string; children: ReactNode; className?: string };

export function MenuLinkItem({ to, icon, shortcut, selected, className, children, ...props }: MenuLinkItemProps) {
  return (
    <BaseMenu.LinkItem
      render={<RouterLink to={to} />}
      data-shortcut={shortcut?.toLowerCase()}
      aria-keyshortcuts={shortcut}
      aria-current={selected ? "page" : undefined}
      className={cx(itemBase, itemClass({}), className)}
      {...props}
    >
      <ItemContent icon={icon} shortcut={shortcut} selected={selected}>
        {children}
      </ItemContent>
    </BaseMenu.LinkItem>
  );
}

export function MenuGroup({ label, children }: { label?: ReactNode; children: ReactNode }) {
  return (
    <BaseMenu.Group>
      {label && <BaseMenu.GroupLabel className="flex h-8 items-center px-2 text-xs text-muted">{label}</BaseMenu.GroupLabel>}
      {children}
    </BaseMenu.Group>
  );
}

export function MenuSeparator() {
  return <BaseMenu.Separator className="-mx-1 my-1 h-px bg-float-line" />;
}

export function MenuSearch({ placeholder, "aria-label": label }: { placeholder?: string; "aria-label": string }) {
  return (
    <div className="-mx-1 -mt-1 mb-1 flex h-10 items-center gap-2 border-b border-float-line px-3">
      <SearchIcon aria-hidden className="size-4 shrink-0 text-muted" />
      <BaseMenu.Input
        aria-label={label}
        placeholder={placeholder}
        className="h-full min-w-0 flex-1 bg-transparent text-ui text-fg outline-none placeholder:text-subtle"
      />
    </div>
  );
}

export function MenuList({ children, className }: { children: ReactNode; className?: string }) {
  return <BaseMenu.List className={cx("max-h-[min(22rem,var(--available-height))] overflow-y-auto outline-none", className)}>{children}</BaseMenu.List>;
}

export function MenuEmpty({ children }: { children: ReactNode }) {
  return <BaseMenu.Empty className="px-2 py-3 text-ui text-muted empty:hidden">{children}</BaseMenu.Empty>;
}
