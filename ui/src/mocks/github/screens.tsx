import type { ReactNode } from "react";
import type { Connection, Provider } from "../../api";
import { Mocked } from "../../components/Mocked";
import { SectionNavPage } from "../../components/SectionNav";
import { ConnectionsView } from "../../pages/settings/Connections";
import { settingsOrder, settingsSections } from "../../pages/settings/sections";
import { screenOrganization } from "../data";
import { usePaths } from "../routes";
import { ConnectGitHubPage } from "./Connect";
import { GitHubConnectionPage } from "./Connection";
import { northwind } from "./fixtures";
import { GitHostsCard } from "./GitHostsCard";

const hetzner: Provider = { name: "hetzner", title: "Hetzner", capabilities: ["servers"], fields: [{ key: "token", secret: true }] };

const servers: Connection = {
  id: "conn_01m9v8b92xe71atb8rm422yxhq",
  organizationId: screenOrganization.id,
  provider: "hetzner",
  name: "Hetzner",
  createdAt: northwind.added.toISOString(),
  updatedAt: northwind.added.toISOString(),
};

function InSettings({ children }: { children: ReactNode }) {
  const { settings } = usePaths();
  const sections = settingsSections();
  return (
    <SectionNavPage
      aria-label="Settings"
      current={settings + sections.connections.path}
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
  "settings-github-none": (
    <InSettings>
      <ConnectionsView role="owner" connections={[]} providers={[hetzner]}>
        <GitHostsCard admin connected={false} />
      </ConnectionsView>
    </InSettings>
  ),
  "settings-github-listed": (
    <InSettings>
      <ConnectionsView role="owner" connections={[servers]} providers={[hetzner]}>
        <GitHostsCard admin />
      </ConnectionsView>
    </InSettings>
  ),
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
