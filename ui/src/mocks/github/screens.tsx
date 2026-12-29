import type { ReactNode } from "react";
import { Mocked } from "../../components/Mocked";
import { SectionNavPage } from "../../components/SectionNav";
import { settingsOrder, settingsSections } from "../../pages/settings/sections";
import { usePaths } from "../routes";
import { ConnectGitHubPage } from "./Connect";
import { GitHubConnectionPage } from "./Connection";
import { northwind } from "./fixtures";
import { GitHostsPage } from "./GitHosts";

function InSettings({ children }: { children: ReactNode }) {
  const { settings } = usePaths();
  const sections = settingsSections();
  return (
    <SectionNavPage
      aria-label="Settings"
      current={settings + sections.git.path}
      sections={settingsOrder.map((key) => ({ label: sections[key].title, to: settings + sections[key].path, icon: sections[key].icon }))}
    >
      {children}
    </SectionNavPage>
  );
}

const mocked = (page: ReactNode) => (
  <InSettings>
    <Mocked>{page}</Mocked>
  </InSettings>
);

export const gitHubScreens: Record<string, ReactNode> = {
  "settings-github-none": mocked(<GitHostsPage admin connected={false} />),
  "settings-github-none-member": mocked(<GitHostsPage admin={false} connected={false} />),
  "settings-github-listed": mocked(<GitHostsPage admin />),
  "settings-github-listed-unfinished": mocked(<GitHostsPage admin pending="repositories" />),
  "settings-github-listed-approval": mocked(<GitHostsPage admin pending="approval" />),
  "settings-github-listed-problem": mocked(<GitHostsPage admin problem="uninstalled" />),
  "settings-github-connect": mocked(<ConnectGitHubPage />),
  "settings-github-connect-private-address": mocked(<ConnectGitHubPage notice="private-address" />),
  "settings-github-connect-expired": mocked(<ConnectGitHubPage notice="expired" initialLogin={northwind.account} />),
  "settings-github-repositories": mocked(<ConnectGitHubPage step={1} initialLogin={northwind.account} />),
  "settings-github-approval": mocked(<ConnectGitHubPage step={1} notice="approval" initialLogin={northwind.account} />),
  "settings-github-connected": mocked(<GitHubConnectionPage />),
  "settings-github-connected-member": mocked(<GitHubConnectionPage admin={false} />),
  "settings-github-connected-empty": mocked(<GitHubConnectionPage connection={{ ...northwind, repositories: [] }} />),
  "settings-github-uninstalled": mocked(<GitHubConnectionPage problem="uninstalled" />),
  "settings-github-suspended": mocked(<GitHubConnectionPage problem="suspended" />),
  "settings-github-unreachable": mocked(<GitHubConnectionPage problem="unreachable" />),
  "settings-github-permissions": mocked(<GitHubConnectionPage problem="permissions" />),
  "settings-github-disconnect": mocked(<GitHubConnectionPage disconnecting />),
};
