import { AlertsIcon, BranchIcon, CloudIcon, MembersIcon, SettingsIcon, StorageIcon, type Icon } from "../../components/icons";
import { t } from "../../lang";

export type SettingsKey = "general" | "members" | "connections" | "source" | "storage" | "notifications";

export const settingsOrder: SettingsKey[] = ["general", "members", "connections", "source", "storage", "notifications"];

export function settingsSections(): Record<SettingsKey, { title: string; path: string; icon: Icon }> {
  return {
    general: { title: t("General"), path: "", icon: SettingsIcon },
    members: { title: t("Members"), path: "/members", icon: MembersIcon },
    connections: { title: t("Connections"), path: "/connections", icon: CloudIcon },
    source: { title: t("Source control"), path: "/source-control", icon: BranchIcon },
    storage: { title: t("Backup storage"), path: "/storage", icon: StorageIcon },
    notifications: { title: t("Notifications"), path: "/notifications", icon: AlertsIcon },
  };
}

export function settingsPath(organizationId: string, key: SettingsKey) {
  return `/${organizationId}/settings${settingsSections()[key].path}`;
}
