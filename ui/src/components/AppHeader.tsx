import type { ReactNode } from "react";
import { Link as RouterLink } from "react-router";
import { cx } from "./cx";
import { SearchIcon } from "./icons";
import { Kbd } from "./Kbd";
import { LogoMark } from "./Logo";

type AppHeaderProps = {
  scope: ReactNode;
  onSearch: () => void;
  notifications: ReactNode;
  account: ReactNode;
  tabs?: ReactNode;
  home?: string;
  className?: string;
};

export function AppHeader({ scope, onSearch, notifications, account, tabs, home = "/", className }: AppHeaderProps) {
  return (
    <header className={cx("bg-frame [--hover-active:var(--frame-hover-active)] [--hover:var(--frame-hover)]", className)}>
      <div className="mx-auto max-w-[calc(1248px+4rem)] px-8 max-sm:px-4">
        <div className="flex h-14 items-center gap-2">
          <RouterLink
            to={home}
            aria-label="deploykit home"
            // On dark the blue tile's edge fades into the page, so it takes a faint white rim (brand/README.md).
            className="focus-ring relative mr-1 inline-flex shrink-0 rounded-[7.5px]"
          >
            <LogoMark size={24} aria-hidden />
          </RouterLink>
          {scope}
          <div className="flex-1" />
          <button
            type="button"
            onClick={onSearch}
            aria-label="Search or jump to"
            aria-keyshortcuts="Meta+K Control+K"
            className="focus-ring flex h-8 w-60 items-center gap-2 rounded-md border border-control bg-surface pr-1.5 pl-2.5 text-ui text-muted shadow-e1 transition-[border-color] duration-100 ease-out hover:border-check max-sm:w-8 max-sm:justify-center max-sm:px-0"
          >
            <SearchIcon aria-hidden className="size-4 shrink-0" />
            <span className="flex-1 truncate text-left max-sm:hidden">Search or jump to</span>
            <Kbd aria-hidden className="bg-page max-sm:hidden">
              ⌘K
            </Kbd>
          </button>
          <div className="ml-1 flex items-center gap-1">
            {notifications}
            {account}
          </div>
        </div>
        {tabs}
      </div>
    </header>
  );
}
