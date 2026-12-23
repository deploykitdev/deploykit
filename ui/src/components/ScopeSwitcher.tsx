import type { RefObject } from "react";
import { cx } from "./cx";
import { AddIcon, ServerIcon, SettingsIcon, SwitchIcon, SiteIcon } from "./icons";
import { Menu, MenuEmpty, MenuGroup, MenuLinkItem, MenuList, MenuPopup, MenuSearch, MenuSeparator, MenuTrigger } from "./Menu";

export type ScopeLink = { name: string; to: string };

type ScopeSwitcherProps = {
  organization: ScopeLink;
  organizations: ScopeLink[];
  /**
   * The site or server you are inside; leave it out on the organization's own
   * pages. One of those with places inside it, such as Settings, is a
   * plain crumb in sans with nothing to switch to.
   */
  scope?: ScopeLink & { kind: "site" | "server" | "page" };
  sites: ScopeLink[];
  servers: ScopeLink[];
  settingsTo?: string;
  createTo?: string;
  open?: "organization" | "scope";
  /** Where open menus mount; the body by default. */
  container?: HTMLElement | RefObject<HTMLElement | null> | null;
};

const crumb =
  "focus-ring inline-flex h-8 max-w-60 items-center gap-1.5 rounded-md px-2 text-sm transition-colors duration-100 ease-out hover:bg-hover aria-expanded:bg-hover";

export function ScopeSwitcher({ organization, organizations, scope, sites, servers, settingsTo, createTo, open, container }: ScopeSwitcherProps) {
  const forced = open !== undefined;
  const switchable = organizations.length > 1 || Boolean(settingsTo || createTo) || open === "organization";
  return (
    <nav aria-label="Scope" className="flex min-w-0 items-center gap-0.5">
      <div className={cx("flex items-center", scope && "max-sm:hidden")}>
        {switchable ? (
          <Menu open={forced ? open === "organization" : undefined} modal={forced ? false : undefined}>
            <MenuTrigger
              render={
                <button type="button" aria-label={`Organization: ${organization.name}`} className={cx(crumb, scope ? "text-muted hover:text-fg" : "font-semibold text-fg")}>
                  <span className="truncate">{organization.name}</span>
                  <SwitchIcon aria-hidden className="size-3.5 shrink-0 text-muted" />
                </button>
              }
            />
            <MenuPopup container={container} className="w-60">
              <MenuGroup label="Organizations">
                {organizations.map((t) => (
                  <MenuLinkItem key={t.to} to={t.to} selected={t.to === organization.to}>
                    {t.name}
                  </MenuLinkItem>
                ))}
              </MenuGroup>
              {(settingsTo || createTo) && <MenuSeparator />}
              {settingsTo && (
                <MenuLinkItem to={settingsTo} icon={SettingsIcon}>
                  Organization settings
                </MenuLinkItem>
              )}
              {createTo && (
                <MenuLinkItem to={createTo} icon={AddIcon}>
                  Create organization
                </MenuLinkItem>
              )}
            </MenuPopup>
          </Menu>
        ) : (
          <span className={cx("inline-flex h-8 max-w-60 items-center px-2 text-sm", scope ? "text-muted" : "font-semibold text-fg")}>
            <span className="truncate">{organization.name}</span>
          </span>
        )}
      </div>
      {scope?.kind === "page" && (
        <>
          <span aria-hidden className="select-none px-0.5 text-sm text-control max-sm:hidden">
            /
          </span>
          <span aria-current="page" className="inline-flex h-8 max-w-60 items-center px-2 text-sm font-semibold text-fg">
            <span className="truncate">{scope.name}</span>
          </span>
        </>
      )}
      {scope && scope.kind !== "page" && (
        <>
          <span aria-hidden className="select-none px-0.5 text-sm text-control max-sm:hidden">
            /
          </span>
          <Menu filterable open={forced ? open === "scope" : undefined} modal={forced ? false : undefined}>
            <MenuTrigger
              render={
                <button type="button" aria-label={`${scope.kind === "site" ? "Site" : "Server"}: ${scope.name}`} className={cx(crumb, "font-mono font-semibold text-fg")}>
                  <span className="truncate">{scope.name}</span>
                  <SwitchIcon aria-hidden className="size-3.5 shrink-0 text-muted" />
                </button>
              }
            />
            <MenuPopup container={container} className="w-72">
              <MenuSearch aria-label="Find a site or server" placeholder="Find a site or server" />
              <MenuEmpty>No site or server by that name.</MenuEmpty>
              <MenuList>
                {sites.length > 0 && (
                  <MenuGroup label="Sites">
                    {sites.map((s) => (
                      <MenuLinkItem key={s.to} to={s.to} icon={SiteIcon} selected={s.to === scope.to} className="font-mono">
                        {s.name}
                      </MenuLinkItem>
                    ))}
                  </MenuGroup>
                )}
                {servers.length > 0 && (
                  <MenuGroup label="Servers">
                    {servers.map((s) => (
                      <MenuLinkItem key={s.to} to={s.to} icon={ServerIcon} selected={s.to === scope.to} className="font-mono">
                        {s.name}
                      </MenuLinkItem>
                    ))}
                  </MenuGroup>
                )}
              </MenuList>
            </MenuPopup>
          </Menu>
        </>
      )}
    </nav>
  );
}
