import { Autocomplete } from "@base-ui/react/autocomplete";
import { Dialog as BaseDialog } from "@base-ui/react/dialog";
import { useEffect, useId, useMemo, useState, type ReactNode } from "react";
import { cx } from "./cx";
import { SearchIcon, type Icon } from "./icons";
import { Kbd } from "./Kbd";

export type PaletteItem = {
  id: string;
  label: string;
  group: string;
  icon?: Icon;
  mono?: boolean;
  meta?: ReactNode;
  onSelect: () => void;
};

type Group = { value: string; items: PaletteItem[] };

type CommandPaletteProps = {
  items: PaletteItem[];
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  defaultQuery?: string;
  /** Mounts it inside this box without trapping focus or locking the page, for previews. */
  container?: HTMLElement | null;
};

export function CommandPalette({ items, open: openProp, onOpenChange, defaultQuery = "", container }: CommandPaletteProps) {
  const [openState, setOpenState] = useState(false);
  const open = openProp ?? openState;
  const [query, setQuery] = useState(defaultQuery);
  const keysId = useId();
  const inPlace = container !== undefined;

  function change(next: boolean) {
    if (openProp === undefined) setOpenState(next);
    onOpenChange?.(next);
  }

  // Open with a fresh query, however it was opened; picking an item can
  // leave its label in the field.
  useEffect(() => {
    if (open) setQuery(defaultQuery);
  }, [open, defaultQuery]);

  useEffect(() => {
    if (inPlace) return;
    function onKey(e: KeyboardEvent) {
      if ((e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === "k") {
        e.preventDefault();
        change(!open);
      }
    }
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  });

  const groups = useMemo(() => {
    const byName = new Map<string, Group>();
    for (const item of items) {
      let g = byName.get(item.group);
      if (!g) byName.set(item.group, (g = { value: item.group, items: [] }));
      g.items.push(item);
    }
    return [...byName.values()];
  }, [items]);

  return (
    <BaseDialog.Root open={open} onOpenChange={(o) => change(o)} modal={inPlace ? false : true}>
      <BaseDialog.Portal container={container}>
        <BaseDialog.Backdrop
          forceRender={inPlace}
          className={cx(
            "inset-0 z-50 bg-(--scrim) transition-opacity duration-200 ease-out data-starting-style:opacity-0 data-ending-style:opacity-0 data-ending-style:duration-100 data-ending-style:ease-in",
            inPlace ? "absolute rounded-lg" : "fixed",
          )}
        />
        <BaseDialog.Popup
          aria-label="Search or jump to"
          initialFocus={inPlace ? false : undefined}
          className={cx(
            "left-1/2 z-50 flex w-[560px] max-w-[calc(100%-2rem)] -translate-x-1/2 flex-col overflow-hidden rounded-xl border border-float-line bg-float text-fg shadow-e3 outline-none",
            "transition-[opacity,scale] duration-200 ease-out data-starting-style:scale-[0.98] data-starting-style:opacity-0 data-ending-style:opacity-0 data-ending-style:duration-100 data-ending-style:ease-in",
            inPlace ? "absolute top-10" : "fixed top-[14vh]",
          )}
        >
          <Autocomplete.Root
            open
            inline
            items={groups}
            itemToStringValue={(item: PaletteItem) => item.label}
            value={query}
            onValueChange={setQuery}
            autoHighlight="always"
            keepHighlight
          >
            <div className="flex h-12 items-center gap-2.5 border-b border-float-line px-4">
              <SearchIcon aria-hidden className="size-4 shrink-0 text-muted" />
              <Autocomplete.Input
                aria-label="Search or jump to"
                aria-describedby={keysId}
                placeholder="Search sites, servers and actions"
                className="h-full min-w-0 flex-1 bg-transparent text-sm text-fg outline-none placeholder:text-subtle"
              />
            </div>
            <div className="max-h-[min(400px,60vh)] overflow-y-auto overscroll-contain">
              <Autocomplete.Empty className="px-4 py-10 text-center text-ui text-muted empty:hidden">
                No sites, servers or actions match “{query}”.
              </Autocomplete.Empty>
              <Autocomplete.List className="p-1.5 empty:hidden">
                {(group: Group) => (
                  <Autocomplete.Group key={group.value} items={group.items} className="not-last:mb-1">
                    <Autocomplete.GroupLabel className="flex h-8 items-center px-2.5 text-xs text-muted">{group.value}</Autocomplete.GroupLabel>
                    <Autocomplete.Collection>
                      {(item: PaletteItem) => (
                        <Autocomplete.Item
                          key={item.id}
                          value={item}
                          onClick={() => {
                            item.onSelect();
                            change(false);
                          }}
                          className="group flex h-10 cursor-default select-none items-center gap-2.5 rounded-md px-2.5 text-ui outline-none data-highlighted:bg-float-hover"
                        >
                          {item.icon && <item.icon aria-hidden className="size-4 shrink-0 text-muted group-data-highlighted:text-muted-float" />}
                          <span className={cx("min-w-0 flex-1 truncate", item.mono && "font-mono")}>
                            <Matched text={item.label} query={query} />
                          </span>
                          {item.meta && <span className="shrink-0 text-xs text-muted group-data-highlighted:text-muted-float">{item.meta}</span>}
                        </Autocomplete.Item>
                      )}
                    </Autocomplete.Collection>
                  </Autocomplete.Group>
                )}
              </Autocomplete.List>
            </div>
            <div id={keysId} className="flex h-10 items-center gap-4 border-t border-float-line bg-float-footer px-4 text-xs text-muted">
              <span className="flex items-center gap-1.5">
                <Kbd className="border-float-line!">↑</Kbd>
                <Kbd className="border-float-line!">↓</Kbd>
                to move
              </span>
              <span className="flex items-center gap-1.5">
                <Kbd className="border-float-line!">↵</Kbd>
                to open
              </span>
              <span className="flex items-center gap-1.5">
                <Kbd className="border-float-line!">esc</Kbd>
                to close
              </span>
            </div>
          </Autocomplete.Root>
          <BaseDialog.Close className="sr-only">Close</BaseDialog.Close>
        </BaseDialog.Popup>
      </BaseDialog.Portal>
    </BaseDialog.Root>
  );
}

function Matched({ text, query }: { text: string; query: string }) {
  const q = query.trim();
  const at = q ? text.toLowerCase().indexOf(q.toLowerCase()) : -1;
  if (at < 0) return <span className="text-fg">{text}</span>;
  const rest = "text-muted group-data-highlighted:text-muted-float";
  return (
    <>
      <span className={rest}>{text.slice(0, at)}</span>
      <span className="font-medium text-fg">{text.slice(at, at + q.length)}</span>
      <span className={rest}>{text.slice(at + q.length)}</span>
    </>
  );
}
