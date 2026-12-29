import type { ReactNode } from "react";
import { Outlet, useLocation } from "react-router";
import { PageHeader } from "../../components/PageHeader";
import { SectionNavPage } from "../../components/SectionNav";
import { t } from "../../lang";
import { useOrganization } from "../organization/OrganizationLayout";
import { settingsOrder, settingsPath, settingsSections, type SettingsKey } from "./sections";

// The list stays mounted while the page changes, so its fill slides to the new section.
export function SettingsLayout() {
  const { organization } = useOrganization();
  const { pathname } = useLocation();
  const sections = settingsSections();
  const here = pathname.replace(/\/+$/, "");
  const paths = settingsOrder.map((key) => settingsPath(organization.id, key));
  const current = paths.find((path) => path === here) ?? paths.slice(1).find((path) => here.startsWith(`${path}/`)) ?? here;
  return (
    <SectionNavPage
      aria-label={t("Settings")}
      current={current}
      sections={settingsOrder.map((key) => ({ label: sections[key].title, to: settingsPath(organization.id, key), icon: sections[key].icon }))}
    >
      <Outlet />
    </SectionNavPage>
  );
}

export function SettingsPage({ section, facts, actions, children }: { section: SettingsKey; facts?: ReactNode[]; actions?: ReactNode; children: ReactNode }) {
  const s = settingsSections()[section];
  return (
    <>
      <PageHeader title={s.title} documentTitle={[s.title, t("Settings")]} facts={facts} actions={actions} />
      <div className="mt-6 flex flex-col gap-6">{children}</div>
    </>
  );
}
