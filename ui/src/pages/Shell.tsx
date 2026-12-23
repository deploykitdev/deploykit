import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { Outlet, useLocation, useNavigate } from "react-router";
import { api, ApiError, type Organization, type Session, type User } from "../api";
import { AccountMenu } from "../components/AccountMenu";
import { Alert } from "../components/Alert";
import { AppHeader } from "../components/AppHeader";
import { CommandPalette, type PaletteItem } from "../components/CommandPalette";
import { cx } from "../components/cx";
import { ActivityIcon, AppIcon, CatalogIcon, ServerIcon, SettingsIcon, SignOutIcon, type Icon } from "../components/icons";
import { NotificationsMenu } from "../components/NotificationsMenu";
import { ScopeSwitcher, type ScopeLink } from "../components/ScopeSwitcher";
import { Tabs, type Tab } from "../components/Tabs";
import { useToast } from "../components/Toast";
import { t } from "../lang";
import { ConfirmGate } from "./Confirm";

function places(base: string): { label: string; to: string; icon?: Icon }[] {
  return [
    { label: t("Overview"), to: base || "/" },
    { label: t("Apps"), to: `${base}/apps`, icon: AppIcon },
    { label: t("Servers"), to: `${base}/servers`, icon: ServerIcon },
    { label: t("Catalog"), to: `${base}/catalog`, icon: CatalogIcon },
    { label: t("Activity"), to: `${base}/activity`, icon: ActivityIcon },
    { label: t("Settings"), to: `${base}/settings`, icon: SettingsIcon },
  ];
}

export type ShellOrganization = Pick<Organization, "id" | "name">;

type ShellValue = {
  user: User;
  setUser: (user: User) => void;
  sessionId: string;
  organizations: Organization[];
  reloadOrganizations: () => Promise<void>;
  homeOrganization: Organization | null;
};

const ShellContext = createContext<ShellValue | null>(null);

export function useShell() {
  const value = useContext(ShellContext);
  if (!value) throw new Error("useShell is for pages under the Shell");
  return value;
}

export type ShellHeader = {
  scope?: ScopeLink;
  kind?: "site" | "server" | "page";
  sites?: ScopeLink[];
  servers?: ScopeLink[];
  tabs: Tab[];
  tabsLabel: string;
  /** The current tab's path, where the URL alone doesn't say. */
  current?: string;
};

const HeaderContext = createContext<(header: ShellHeader | null) => void>(() => {});
const ShellOrganizationContext = createContext<(organization: ShellOrganization | null) => void>(() => {});

export function useShellOrganization(organization: ShellOrganization | null) {
  const set = useContext(ShellOrganizationContext);
  const id = organization?.id;
  const name = organization?.name;
  useLayoutEffect(() => {
    set(id && name !== undefined ? { id, name } : null);
  }, [set, id, name]);
}

const lastOrganizationKey = "deploykit.organization";

function lastOrganization(): string | null {
  try {
    return localStorage.getItem(lastOrganizationKey);
  } catch {
    return null;
  }
}

function rememberOrganization(id: string) {
  try {
    localStorage.setItem(lastOrganizationKey, id);
  } catch {
  }
}

export function useShellHeader(header: ShellHeader | null) {
  const set = useContext(HeaderContext);
  // Pages build the header afresh each render; compare it by value.
  const key = JSON.stringify(header);
  useLayoutEffect(() => {
    set(header);
    return () => set(null);
  }, [set, key]);
}

export function Shell() {
  const navigate = useNavigate();
  const toast = useToast();
  const [session, setSession] = useState<Session | null>(null);
  const [organizations, setOrganizations] = useState<Organization[] | null>(null);
  const [current, setCurrent] = useState<ShellOrganization | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    Promise.all([api.session(), api.organizations()])
      .then(([s, list]) => {
        if (cancelled) return;
        setSession(s);
        setOrganizations(list.organizations);
      })
      .catch((err) => {
        if (cancelled) return;
        if (err instanceof ApiError && err.status === 401) {
          navigate("/login", { replace: true });
          return;
        }
        setError(err instanceof ApiError ? err.message : "Something went wrong. Reload the page to try again.");
      });
    return () => {
      cancelled = true;
    };
  }, [navigate]);

  const reloadOrganizations = useCallback(async () => {
    const list = await api.organizations();
    setOrganizations(list.organizations);
  }, []);

  const showOrganization = useCallback((organization: ShellOrganization | null) => {
    if (!organization) return;
    rememberOrganization(organization.id);
    setCurrent(organization);
    setOrganizations((list) => list && list.map((o) => (o.id === organization.id && o.name !== organization.name ? { ...o, name: organization.name } : o)));
  }, []);

  // An organization joined or made since the list loaded, as in another tab,
  // is listed once it is visited.
  const relisted = useRef(new Set<string>());
  useEffect(() => {
    if (!current || !organizations || organizations.some((o) => o.id === current.id) || relisted.current.has(current.id)) return;
    relisted.current.add(current.id);
    reloadOrganizations().catch(() => {});
  }, [current, organizations, reloadOrganizations]);

  async function logOut() {
    try {
      await api.logOut();
    } catch (err) {
      // Still logged in: say so rather than pretend otherwise.
      if (!(err instanceof ApiError && err.status === 401)) {
        toast.add({ type: "error", title: "Couldn't log out", description: err instanceof ApiError ? err.message : "Try again." });
        return;
      }
    }
    navigate("/login", { replace: true });
  }

  if (error) {
    return (
      <main className="mx-auto max-w-[400px] px-6 pt-[20vh]">
        <Alert status="error" title={error} />
      </main>
    );
  }
  const user = session?.user;
  if (!session || !user || !organizations) return null;

  const last = lastOrganization();
  const home = organizations.find((o) => o.id === last) ?? organizations[0] ?? null;
  const stillMember = current && organizations.some((o) => o.id === current.id);
  const headerOrganization = stillMember ? current : home;
  return (
    <ShellOrganizationContext.Provider value={showOrganization}>
      <ShellView
        user={user}
        sessionId={session.id}
        organization={headerOrganization}
        organizations={organizations}
        reloadOrganizations={reloadOrganizations}
        homeOrganization={home}
        onLogOut={logOut}
        onUserChange={(u) => setSession((s) => s && { ...s, user: u })}
      >
        <Outlet />
      </ShellView>
      <ConfirmGate email={user.email} />
    </ShellOrganizationContext.Provider>
  );
}

export function ShellView({
  user,
  sessionId = "",
  organization,
  organizations = [],
  reloadOrganizations = async () => {},
  homeOrganization = null,
  onLogOut = () => {},
  onUserChange = () => {},
  current,
  children,
}: {
  user: User;
  /** The session the app is logged in with; "" where there is none, as in screens. */
  sessionId?: string;
  organization: ShellOrganization | null;
  organizations?: Organization[];
  reloadOrganizations?: () => Promise<void>;
  homeOrganization?: Organization | null;
  onLogOut?: () => void;
  onUserChange?: (user: User) => void;
  /** The current tab's path; the URL decides it when left out, as in the app. */
  current?: string;
  children: ReactNode;
}) {
  const navigate = useNavigate();
  const { pathname } = useLocation();
  const [searching, setSearching] = useState(false);
  const [header, setHeader] = useState<ShellHeader | null>(null);
  // The panel scrolls, not the window, so each place starts at its top and
  // takes focus, so Space, Page Down and the arrows scroll it, and the next
  // Tab goes into the page.
  const panel = useRef<HTMLElement>(null);
  useLayoutEffect(() => {
    panel.current?.scrollTo({ top: 0 });
    panel.current?.focus({ preventScroll: true });
  }, [pathname]);
  const base = organization?.id ? `/${organization.id}` : "";
  const here = organization ? places(base) : [];
  const commands: PaletteItem[] = [
    ...here.map((p) => ({ id: p.to, label: p.label, group: t("Go to"), icon: p.icon, onSelect: () => navigate(p.to) })),
    { id: "log-out", label: t("Log out"), group: t("Account"), icon: SignOutIcon, onSelect: onLogOut },
  ];
  const scopes = organizations.length > 1 ? organizations.map((o) => ({ name: o.name, to: `/${o.id}` })) : [];
  return (
    <ShellContext.Provider value={{ user, setUser: onUserChange, sessionId, organizations, reloadOrganizations, homeOrganization }}>
      <HeaderContext.Provider value={setHeader}>
        <div className="flex h-dvh flex-col bg-frame">
          <AppHeader
            // Inset like the panel (8px and its border), so the header's
            // column lines up with the page's at every width.
            className="shrink-0 sm:px-[9px]"
            scope={
              organization && (
                <div className={cx("min-w-0", header?.kind !== "server" && "[&_button]:font-sans")}>
                  <ScopeSwitcher
                    organization={{ name: organization.name, to: base || "/" }}
                    organizations={scopes}
                    scope={header?.scope ? { kind: header.kind ?? "site", ...header.scope } : undefined}
                    sites={header?.sites ?? []}
                    servers={header?.servers ?? []}
                  />
                </div>
              )
            }
            onSearch={() => setSearching(true)}
            notifications={<NotificationsMenu notifications={[]} />}
            account={<AccountMenu user={user} settingsTo="/account" onSignOut={onLogOut} />}
            tabs={
              // A new set of tabs takes its underline afresh, without sliding.
              header ? (
                <Tabs key="scope" aria-label={header.tabsLabel} tabs={header.tabs} current={header.current ?? current} />
              ) : (
                here.length > 0 && <Tabs key="organization" aria-label={t("Organization")} tabs={here.map(({ label, to }) => ({ label, to }))} current={current} />
              )
            }
          />
          <div className="min-h-0 flex-1 px-2 pb-2 max-sm:px-0 max-sm:pb-0">
            <main
              ref={panel}
              data-page-panel
              tabIndex={-1}
              className="relative outline-none h-full overflow-y-auto overscroll-contain rounded-xl border border-line bg-page shadow-[var(--e1)] [scrollbar-gutter:stable_both-edges] [scrollbar-width:thin] max-sm:rounded-none max-sm:border-x-0 max-sm:border-b-0"
            >
              <div className="mx-auto max-w-[calc(1248px+4rem)] px-8 pt-8 pb-16 max-sm:px-4">{children}</div>
            </main>
          </div>
        </div>
        <CommandPalette items={commands} open={searching} onOpenChange={setSearching} />
      </HeaderContext.Provider>
    </ShellContext.Provider>
  );
}
