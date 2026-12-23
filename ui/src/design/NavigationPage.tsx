import { useState, type ReactNode } from "react";
import { AccountMenu } from "../components/AccountMenu";
import { AppHeader } from "../components/AppHeader";
import { BackLink } from "../components/BackLink";
import { Card, CardHeader } from "../components/Card";
import { CommandPalette, type PaletteItem } from "../components/CommandPalette";
import { cx } from "../components/cx";
import { FilterBar } from "../components/FilterBar";
import { AlertsIcon, BranchIcon, CloudIcon, DeployIcon, MembersIcon, RebootIcon, SearchIcon, ServerIcon, SettingsIcon, SiteIcon, StorageIcon } from "../components/icons";
import { Input } from "../components/Input";
import { NotificationsMenu, type Notification } from "../components/NotificationsMenu";
import { LoadMore, Pagination } from "../components/Pagination";
import { ScopeSwitcher, type ScopeLink } from "../components/ScopeSwitcher";
import { SectionNav, type Section as NavSection } from "../components/SectionNav";
import { Segmented, type SegmentedOption } from "../components/Segmented";
import { Select } from "../components/Select";
import { StatusLabel } from "../components/StatusLabel";
import { Switch } from "../components/Switch";
import { Tabs, type Tab } from "../components/Tabs";
import { Section, Specimen } from "./Specimen";

function Stage({ className, children }: { className?: string; children: (container: HTMLElement) => ReactNode }) {
  const [el, setEl] = useState<HTMLDivElement | null>(null);
  return (
    <div ref={setEl} className={cx("relative", className)}>
      {el && children(el)}
    </div>
  );
}

const mono = (s: string) => <span className="font-mono">{s}</span>;

const team: ScopeLink = { name: "Northwind", to: "/northwind" };
const teams: ScopeLink[] = [team, { name: "Marta Reis", to: "/marta" }, { name: "Lisbon Studio", to: "/lisbon-studio" }];
const sites: ScopeLink[] = [
  { name: "storefront", to: "/northwind/sites/storefront" },
  { name: "docs", to: "/northwind/sites/docs" },
  { name: "api", to: "/northwind/sites/api" },
];
const servers: ScopeLink[] = [
  { name: "fra-web-1", to: "/northwind/servers/fra-web-1" },
  { name: "nyc-db-1", to: "/northwind/servers/nyc-db-1" },
];
const storefront = { ...sites[0], kind: "site" as const };
const fraWeb = { ...servers[0], kind: "server" as const };

const notifications: Notification[] = [
  {
    id: "n1",
    kind: "unreachable",
    title: <>{mono("nyc-db-1")} is unreachable</>,
    where: "Northwind",
    time: "12:58",
    fullTime: "Tue 15 Dec 2026, 12:58:04 CET",
    dateTime: "2026-12-15T12:58:04+01:00",
    unread: true,
    to: "/northwind/servers/nyc-db-1",
  },
  {
    id: "n2",
    kind: "error",
    title: <>Deploy of {mono("storefront")} failed</>,
    where: mono("storefront"),
    time: "12:41",
    fullTime: "Tue 15 Dec 2026, 12:41:37 CET",
    dateTime: "2026-12-15T12:41:37+01:00",
    unread: true,
    to: "/northwind/sites/storefront/deployments/218",
  },
  {
    id: "n3",
    kind: "warning",
    title: <>{mono("fra-web-1")} disk almost full</>,
    where: "Northwind",
    time: "Yesterday 17:20",
    fullTime: "Mon 14 Dec 2026, 17:20:11 CET",
    dateTime: "2026-12-14T17:20:11+01:00",
    to: "/northwind/servers/fra-web-1",
  },
  {
    id: "n4",
    kind: "success",
    title: <>Deployed {mono("docs")}</>,
    where: mono("docs"),
    time: "Sat 09:12",
    fullTime: "Sat 12 Dec 2026, 09:12:50 CET",
    dateTime: "2026-12-12T09:12:50+01:00",
    to: "/northwind/sites/docs/deployments/41",
  },
];

const siteTabs: Tab[] = [
  { label: "Overview", to: "/northwind/sites/storefront" },
  { label: "Deployments", to: "/northwind/sites/storefront/deployments" },
  { label: "Logs", to: "/northwind/sites/storefront/logs" },
  { label: "Analytics", to: "/northwind/sites/storefront/analytics" },
  { label: "Domains", to: "/northwind/sites/storefront/domains" },
  { label: "Settings", to: "/northwind/sites/storefront/settings" },
];

const teamTabs: Tab[] = [
  { label: "Overview", to: "/northwind" },
  { label: "Sites", to: "/northwind/sites" },
  { label: "Servers", to: "/northwind/servers" },
  { label: "Activity", to: "/northwind/activity" },
  { label: "Settings", to: "/northwind/settings" },
];

const user = { name: "Marta Reis", email: "marta@northwind.dev" };

const go = () => {};
const paletteItems: PaletteItem[] = [
  ...sites.map((s) => ({ id: s.to, group: "Sites", label: s.name, mono: true, icon: SiteIcon, onSelect: go })),
  ...servers.map((s) => ({ id: s.to, group: "Servers", label: s.name, mono: true, icon: ServerIcon, onSelect: go })),
  { id: "a-deploy", group: "Actions", label: "Deploy storefront", icon: DeployIcon, onSelect: go },
  { id: "a-reboot", group: "Actions", label: "Reboot fra-web-1", icon: RebootIcon, onSelect: go },
];

function LiveHeader({ scope, tabs, current, onSearch }: { scope?: typeof storefront; tabs: Tab[]; current: string; onSearch: () => void }) {
  return (
    <AppHeader
      scope={<ScopeSwitcher organization={team} organizations={teams} scope={scope} sites={sites} servers={servers} settingsTo="/northwind/settings" createTo="/organizations/new" />}
      onSearch={onSearch}
      notifications={<NotificationsMenu notifications={notifications} />}
      account={<AccountMenu user={user} settingsTo="/account" onSignOut={go} />}
      tabs={<Tabs aria-label={scope ? "Site" : "Team"} tabs={tabs} current={current} />}
    />
  );
}

const statusFilter: SegmentedOption<string>[] = [
  { value: "all", label: "All", count: 12 },
  { value: "healthy", label: "Healthy", count: 9 },
  { value: "failing", label: "Failing", count: 2 },
  { value: "stopped", label: "Stopped", count: 1 },
];

const ranges: SegmentedOption<string>[] = [
  { value: "1h", label: "1h" },
  { value: "24h", label: "24h" },
  { value: "7d", label: "7d" },
  { value: "30d", label: "30d" },
];

const frame = "w-full overflow-hidden rounded-lg border border-line";

const settingsSections: NavSection[] = [
  { label: "General", to: "/design/navigation#general", icon: SettingsIcon },
  { label: "Members", to: "/design/navigation#members", icon: MembersIcon },
  { label: "Server providers", to: "/design/navigation#providers", icon: CloudIcon, problem: "DigitalOcean token rejected" },
  { label: "Source control", to: "/design/navigation#source", icon: BranchIcon },
  { label: "Backup storage", to: "/design/navigation#storage", icon: StorageIcon },
  { label: "Notifications", to: "/design/navigation#notifications", icon: AlertsIcon },
];

export default function NavigationPage() {
  const [palette, setPalette] = useState(false);
  const search = () => setPalette(true);
  return (
    <>
      <CommandPalette items={paletteItems} open={palette} onOpenChange={setPalette} />
      <Section title="AppHeader" description="56px on the frame, then 44px of tabs; the page panel's top edge closes it. Live: the crumbs, bell, avatar and search all open.">
        <Specimen name="Inside a site" caption="team, then the site's mono name; the current tab underlined in the accent" wide>
          <div className={cx(frame, "pb-10")}>
            <LiveHeader scope={storefront} tabs={siteTabs} current={siteTabs[1].to} onSearch={search} />
          </div>
        </Specimen>
        <Specimen name="Team-wide" caption="only the team crumb, semibold" wide>
          <div className={cx(frame, "pb-10")}>
            <LiveHeader tabs={teamTabs} current={teamTabs[0].to} onSearch={search} />
          </div>
        </Specimen>
      </Section>

      <Section title="ScopeSwitcher" description="Each crumb opens a menu to move sideways. The current scope is semibold; the team before it is muted.">
        <Specimen name="Team-wide">
          <ScopeSwitcher organization={team} organizations={teams} sites={sites} servers={servers} />
        </Specimen>
        <Specimen name="Inside a site">
          <ScopeSwitcher organization={team} organizations={teams} scope={storefront} sites={sites} servers={servers} />
        </Specimen>
        <Specimen name="Inside a server">
          <ScopeSwitcher organization={team} organizations={teams} scope={fraWeb} sites={sites} servers={servers} />
        </Specimen>
        <Specimen name="Team menu" caption="the current team ticked">
          <Stage className="h-[260px] w-72">
            {(c) => <ScopeSwitcher organization={team} organizations={teams} scope={storefront} sites={sites} servers={servers} settingsTo="/northwind/settings" createTo="/organizations/new" open="organization" container={c} />}
          </Stage>
        </Specimen>
        <Specimen name="Scope menu" caption="search first, then sites, then servers">
          <Stage className="h-[340px] w-80">
            {(c) => <ScopeSwitcher organization={team} organizations={teams} scope={storefront} sites={sites} servers={servers} open="scope" container={c} />}
          </Stage>
        </Specimen>
      </Section>

      <Section title="NotificationsMenu" description="360px under the bell, right-aligned. Unread is a dot, never a count.">
        <Specimen name="Unread" caption="a 6px --fg dot ringed in the frame colour">
          <NotificationsMenu notifications={notifications} />
        </Specimen>
        <Specimen name="All read">
          <NotificationsMenu notifications={notifications.map((n) => ({ ...n, unread: false }))} />
        </Specimen>
        <Specimen name="Open" caption="newest first: status icon, one line, then where and when">
          <Stage className="flex h-[330px] w-[380px] justify-end">{(c) => <NotificationsMenu notifications={notifications} open container={c} />}</Stage>
        </Specimen>
        <Specimen name="Empty">
          <Stage className="flex h-[190px] w-[380px] justify-end">{(c) => <NotificationsMenu notifications={[]} open container={c} />}</Stage>
        </Specimen>
      </Section>

      <Section title="AccountMenu" description="Who you are, the theme as a three-way Segmented, settings, and sign out last.">
        <Specimen name="Open">
          <Stage className="flex h-[260px] w-[300px] justify-end">
            {(c) => <AccountMenu user={user} settingsTo="/account" onSignOut={go} open container={c} />}
          </Stage>
        </Specimen>
      </Section>

      <Section title="Tabs" description="Places inside a scope, as links. The current one is --fg at 500 with the 2px accent underline.">
        <Specimen name="Rest" caption="Deployments is current" wide>
          <div className="w-full border-b border-line px-2">
            <Tabs aria-label="Site" tabs={siteTabs} current={siteTabs[1].to} />
          </div>
        </Specimen>
        <Specimen name="Hover" caption="--fg, no underline or fill" wide>
          <div className="w-full border-b border-line px-2">
            <Tabs aria-label="Site" tabs={siteTabs.map((t, i) => (i === 2 ? { ...t, forceState: "hover" } : t))} current={siteTabs[1].to} />
          </div>
        </Specimen>
        <Specimen name="Focus" caption="32px tall, 8px past the label, keyboard only" wide>
          <div className="w-full border-b border-line px-2">
            <Tabs aria-label="Site" tabs={siteTabs.map((t, i) => (i === 3 ? { ...t, forceState: "focus" } : t))} current={siteTabs[1].to} />
          </div>
        </Specimen>
      </Section>

      <Section title="BackLink" description="On a detail page reached from a list, 8px above the title.">
        <Specimen name="Rest">
          <div>
            <BackLink to="/northwind/sites/storefront/deployments">Deployments</BackLink>
            <h1 className="mt-2 text-2xl/8 font-semibold tracking-[-0.015em]">Deployment #218</h1>
          </div>
        </Specimen>
        <Specimen name="Hover" caption="--fg">
          <BackLink to="/northwind/sites/storefront/deployments" forceState="hover">
            Deployments
          </BackLink>
        </Specimen>
      </Section>

      <Section title="SectionNav" description="The sections of one place that has many, such as the team's settings: a 192px column beside the page, the current one on the inset rounded fill. Below 1024px, one row that scrolls sideways.">
        <Specimen name="Team settings" caption="Members current; a dot marks the section with an open problem">
          <SectionNav aria-label="Settings" current="/design/navigation#members" sections={settingsSections} className="w-48" />
        </Specimen>
        <Specimen name="Filtering a list" caption="no icons; each link ends with its count">
          <SectionNav
            aria-label="Categories"
            current="/design/navigation"
            sections={[
              { label: "All apps", to: "/design/navigation", count: 14 },
              { label: "Analytics", to: "/design/navigation#analytics", count: 2 },
              { label: "Developer tools", to: "/design/navigation#developer-tools", count: 1 },
            ]}
            className="w-48"
          />
        </Specimen>
      </Section>

      <Section title="Segmented" description="Filters within a place, with counts; the selected one is the raised segment. Hover only turns the label --fg.">
        <Specimen name="Status filter">
          <Segmented aria-label="Status" options={statusFilter} defaultValue="all" />
        </Specimen>
        <Specimen name="Hover" caption="Failing">
          <Segmented aria-label="Status" options={statusFilter.map((o) => (o.value === "failing" ? { ...o, forceState: "hover" } : o))} defaultValue="all" />
        </Specimen>
        <Specimen name="Focus" caption="the 2px ring, 4px radius">
          <Segmented aria-label="Status" options={statusFilter.map((o) => (o.value === "healthy" ? { ...o, forceState: "focus" } : o))} defaultValue="all" />
        </Specimen>
        <Specimen name="Range" caption="short labels">
          <Segmented aria-label="Range" options={ranges} defaultValue="24h" />
        </Specimen>
      </Section>

      <Section title="FilterBar" description="16px over the table, controls 8px apart: search, the segmented filter, then selects; at most one control on the right.">
        <Specimen name="A list of deployments" wide>
          <div className="w-full">
            <FilterBar
              search={<Input icon={SearchIcon} placeholder="Search commits and branches" aria-label="Search deployments" />}
              end={
                <Select
                  aria-label="Sort by"
                  prefix="Sort by"
                  defaultValue="newest"
                  options={[
                    { value: "newest", label: "Newest" },
                    { value: "oldest", label: "Oldest" },
                    { value: "duration", label: "Longest" },
                  ]}
                />
              }
            >
              <Segmented aria-label="Status" options={statusFilter} defaultValue="all" />
              <div className="w-40">
                <Select
                  aria-label="Branch"
                  defaultValue="all"
                  options={[
                    { value: "all", label: "All branches" },
                    { value: "main", label: "main" },
                  ]}
                />
              </div>
            </FilterBar>
            <div className="h-10 rounded-lg border border-dashed border-control" aria-hidden />
          </div>
        </Specimen>
        <Specimen name="Logs" caption="a range becomes a select; the live-tail switch sits on the right" wide>
          <div className="w-full">
            <FilterBar
              search={<Input icon={SearchIcon} placeholder="Search log lines" aria-label="Search logs" />}
              end={<Switch label="Live tail" defaultChecked />}
            >
              <div className="w-40">
                <Select
                  aria-label="Range"
                  defaultValue="1h"
                  options={[
                    { value: "1h", label: "Last hour" },
                    { value: "24h", label: "Last 24 hours" },
                    { value: "7d", label: "Last 7 days" },
                  ]}
                />
              </div>
              <div className="w-36">
                <Select
                  aria-label="Level"
                  defaultValue="all"
                  options={[
                    { value: "all", label: "All levels" },
                    { value: "error", label: "Errors" },
                  ]}
                />
              </div>
            </FilterBar>
          </div>
        </Specimen>
      </Section>

      <Section title="Pagination" description="Every full list ends with a footer that says how many rows it shows. Arrows only with more than one page.">
        <Specimen name="More than one page" wide>
          <Card className="w-[560px]">
            <CardHeader title="Deployments" />
            <div className="flex h-14 items-center justify-between px-5">
              <span className="text-sm font-medium">Fix checkout rounding</span>
              <StatusLabel kind="healthy">Live</StatusLabel>
            </div>
            <Pagination from={26} to={50} total={218} noun="deployments" onPrevious={go} onNext={go} />
          </Card>
        </Specimen>
        <Specimen name="First page" caption="previous is disabled">
          <Card className="w-[460px]">
            <Pagination from={1} to={25} total={218} noun="deployments" onNext={go} className="rounded-t-[7px] border-t-0" />
          </Card>
        </Specimen>
        <Specimen name="All of them" caption="no arrows, still a count">
          <Card className="w-[460px]">
            <Pagination from={1} to={3} total={3} noun="sites" className="rounded-t-[7px] border-t-0" />
          </Card>
        </Specimen>
        <Specimen name="Load more" caption="streams such as logs">
          <div className="w-[460px] rounded-lg border border-line bg-inset">
            <LoadMore onClick={go}>Load older lines</LoadMore>
          </div>
        </Specimen>
        <Specimen name="Loading more">
          <div className="w-[460px] rounded-lg border border-line bg-inset">
            <LoadMore onClick={go} busy>
              Loading older lines
            </LoadMore>
          </div>
        </Specimen>
      </Section>
    </>
  );
}
