import type { ReactNode } from "react";
import { plausible, screenOrganization, supabase } from "./data";
import { Mocked } from "../components/Mocked";
import { ShellView } from "../pages/Shell";
import { NewAppPage } from "./catalog/New";
import { people } from "./catalog/data";
import { ConnectGitHubPage } from "./github/Connect";
import { GitHubConnectionPage } from "./github/Connection";
import { GitHostsPage } from "./github/GitHosts";
import { gitHubScreens } from "./github/screens";
import { AppLarge } from "./manage/AppLarge";
import { AppStack } from "./manage/AppStack";
import { AppUpdate } from "./manage/AppUpdate";
import { ServiceDetail } from "./manage/ServiceDetail";
import { NotDrawn } from "./NotDrawn";
import { mockPages, type MockPage, type MockSettings } from "./paths";
import { Home } from "./team/overview/Home";
import { largeTeam } from "./team/overview/team";
import { order as settingsOrder } from "./team/settings/sections";
import { AccountSettings } from "./account/Account";
import { useOrganization } from "../pages/organization/OrganizationLayout";
import { canChangeConnections } from "../pages/organization/roles";
import { accountOrder, accountPath, type AccountKey } from "../pages/account/sections";
import { SettingsIndex, SettingsLongPage, SettingsSection, SettingsSectionNav, SettingsSubPage, SettingsTabs } from "./team/settings/variants";

const pages: Record<MockPage, ReactNode> = {
  overview: <Home />,
  "apps-new": <NewAppPage />,
  "app-stack": <AppStack />,
  "app-large": <AppLarge />,
  "service-detail": <ServiceDetail />,
  "app-update": <AppUpdate />,
  "app-stack-not-drawn": <NotDrawn app={plausible} />,
  "app-large-not-drawn": <NotDrawn app={supabase} />,
};

const overviews: { name: string; page: ReactNode }[] = [
  { name: "overview-quiet", page: <Home quiet /> },
  { name: "overview-scale", page: <Home team={largeTeam} /> },
  { name: "overview-scale-quiet", page: <Home team={largeTeam} quiet /> },
];

const settings: { name: string; page: ReactNode }[] = [
  ...settingsOrder.map((key) => ({ name: `settings-a-${key}`, page: <SettingsTabs section={key} /> })),
  { name: "settings-b", page: <SettingsLongPage /> },
  { name: "settings-c", page: <SettingsIndex /> },
  { name: "settings-c-storage", page: <SettingsSubPage section="storage" /> },
  ...settingsOrder.map((key) => ({ name: `settings-d-${key}`, page: <SettingsSectionNav section={key} /> })),
];

const larges: { name: string; page: ReactNode }[] = [
  { name: "app-large-problems-open", page: <AppLarge open /> },
  { name: "app-large-problems-3-open", page: <AppLarge several open /> },
];

// The built Tokens page replaced its drawing; the other sections keep theirs.
const mockedAccount: AccountKey[] = accountOrder.filter((key) => key !== "tokens");

export function MockedPage({ name }: { name: MockPage }) {
  return <Mocked>{pages[name]}</Mocked>;
}

export function MockedSettings({ section }: { section: MockSettings }) {
  return (
    <Mocked>
      <SettingsSection section={section} />
    </Mocked>
  );
}

export function MockedGitHosts() {
  const { organization } = useOrganization();
  return (
    <Mocked>
      <GitHostsPage admin={canChangeConnections(organization.role)} />
    </Mocked>
  );
}

export function MockedConnectGitHub() {
  return (
    <Mocked>
      <ConnectGitHubPage />
    </Mocked>
  );
}

export function MockedGitHubConnection() {
  const { organization } = useOrganization();
  return (
    <Mocked>
      <GitHubConnectionPage admin={canChangeConnections(organization.role)} />
    </Mocked>
  );
}

const drawn = (Object.keys(pages) as MockPage[]).filter((name) => !name.endsWith("-not-drawn"));

export function appScreens(): Record<string, { page: ReactNode }> {
  const user = { id: "usr_01m9v8b92xe71atb8rm422yxhq", ...people.marta, avatarUrl: "", createdAt: "", updatedAt: "" };
  return Object.fromEntries([
    ...overviews.map(({ name, page }) => [
      name,
      {
        page: (
          <ShellView organization={screenOrganization} user={user} current="/">
            <Mocked>{page}</Mocked>
          </ShellView>
        ),
      },
    ]),
    ...larges.map(({ name, page }) => [
      name,
      {
        page: (
          <ShellView organization={screenOrganization} user={user} current="/apps">
            <Mocked>{page}</Mocked>
          </ShellView>
        ),
      },
    ]),
    ...mockedAccount.map((key) => [
      `account-${key}`,
      {
        page: (
          <ShellView organization={screenOrganization} user={user} current={accountPath(key)}>
            <Mocked>
              <AccountSettings section={key} />
            </Mocked>
          </ShellView>
        ),
      },
    ]),
    ...settings.map(({ name, page }) => [
      name,
      {
        page: (
          <ShellView organization={screenOrganization} user={user} current="/settings">
            <Mocked>{page}</Mocked>
          </ShellView>
        ),
      },
    ]),
    ...Object.entries(gitHubScreens).map(([name, page]) => [
      name,
      {
        page: (
          <ShellView organization={screenOrganization} user={user} current="/settings">
            {page}
          </ShellView>
        ),
      },
    ]),
    ...drawn.map((name) => [
      name,
      {
        page: (
          <ShellView organization={screenOrganization} user={user} current={mockPages[name].split("/").slice(0, 2).join("/") || "/"}>
            <Mocked>{pages[name]}</Mocked>
          </ShellView>
        ),
      },
    ]),
  ]);
}
