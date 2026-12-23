import { Combobox } from "@base-ui/react/combobox";
import { useMemo, useState, type ReactNode } from "react";
import { cx } from "./cx";
import { SearchIcon, SelectedIcon, type Icon } from "./icons";
import { boxClass } from "./Input";
import { LinkButton } from "./Link";

export type PickerItem = {
  value: string;
  title: string;
  meta?: ReactNode;
  /** Sorts the list, newest first: the last push, the creation. */
  date: Date;
  icon?: Icon;
};

type PickerListProps = {
  label: string;
  items: PickerItem[];
  value?: string;
  defaultValue?: string;
  onValueChange?: (value: string) => void;
  placeholder?: string;
  noun?: string;
  defaultQuery?: string;
  forceActive?: number;
  className?: string;
};

// Typing changes the query; picking an item, Escape or leaving the field
// never writes the item's name into the search box.
const typed = new Set(["input-change", "input-clear", "clear-press"]);

const highlight = "bg-row-hover outline-1 -outline-offset-1 outline-check";

export function PickerList({ label, items, value, defaultValue, onValueChange, placeholder = "Search", noun = "items", defaultQuery = "", forceActive, className }: PickerListProps) {
  const [own, setOwn] = useState(defaultValue);
  const selected = value ?? own;
  const [query, setQuery] = useState(defaultQuery);
  const sorted = useMemo(() => [...items].sort((a, b) => b.date.getTime() - a.date.getTime()), [items]);
  const current = sorted.find((item) => item.value === selected) ?? null;

  function pick(item: PickerItem | null) {
    if (!item) return;
    if (value === undefined) setOwn(item.value);
    onValueChange?.(item.value);
  }

  return (
    <Combobox.Root
      inline
      open
      items={sorted}
      value={current}
      onValueChange={pick}
      inputValue={query}
      onInputValueChange={(next, details) => typed.has(details.reason) && setQuery(next)}
      itemToStringLabel={(item: PickerItem) => item.title}
      isItemEqualToValue={(a: PickerItem, b: PickerItem) => a.value === b.value}
    >
      <div className={cx("group/picker flex flex-col gap-2", className)}>
        <div className={cx(boxClass(), "flex h-8 items-center")}>
          <SearchIcon aria-hidden className="ml-2.5 size-4 shrink-0 text-muted" />
          <Combobox.Input
            aria-label={`Search ${noun}`}
            placeholder={placeholder}
            spellCheck={false}
            className="h-full min-w-0 flex-1 bg-transparent pr-2.5 pl-2 outline-none placeholder:text-subtle"
          />
        </div>
        <div className="max-h-[248px] overflow-y-auto rounded-md border border-line bg-surface p-1">
          <Combobox.Empty className="flex h-12 items-center justify-center gap-1 text-ui text-muted empty:hidden">
            No {noun} match “{query.trim()}”.
            <LinkButton onClick={() => setQuery("")}>Clear search</LinkButton>
          </Combobox.Empty>
          <Combobox.List aria-label={label} className="empty:hidden">
            {(item: PickerItem, i: number) => (
              <Combobox.Item
                key={item.value}
                value={item}
                className={cx(
                  "flex h-12 cursor-pointer items-center gap-2.5 rounded-md px-2.5 transition-colors duration-100 ease-out data-selected:bg-hover not-data-selected:hover:bg-row-hover",
                  // The keyboard highlight shows only while the search box has focus.
                  "group-focus-within/picker:data-highlighted:outline-1 group-focus-within/picker:data-highlighted:-outline-offset-1 group-focus-within/picker:data-highlighted:outline-check group-focus-within/picker:not-data-selected:data-highlighted:bg-row-hover",
                  i === forceActive && highlight,
                )}
              >
                {item.icon && <item.icon aria-hidden className="size-4 shrink-0 text-muted" />}
                <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                  <span className="truncate font-mono text-ui font-medium text-fg">{item.title}</span>
                  {item.meta && <span className="flex min-w-0 gap-3 truncate text-xs text-muted">{item.meta}</span>}
                </span>
                <Combobox.ItemIndicator className="flex">
                  <SelectedIcon aria-hidden className="size-4 shrink-0 text-fg" />
                </Combobox.ItemIndicator>
              </Combobox.Item>
            )}
          </Combobox.List>
        </div>
      </div>
    </Combobox.Root>
  );
}
