import { AppearanceIcon, ProfileIcon, SecurityIcon, SessionsIcon, TokenIcon, type Icon } from "../../components/icons";
import { t } from "../../lang";

// They sit at /account, outside the organization's tabs, since a person can
// belong to several organizations.

export type AccountKey = "profile" | "security" | "sessions" | "tokens" | "appearance";

export const accountOrder: AccountKey[] = ["profile", "security", "sessions", "tokens", "appearance"];

/**
 * It is a function so the titles are in the locale of the moment.
 */
export function accountSections(): Record<AccountKey, { title: string; path: string; icon: Icon }> {
  return {
    profile: { title: t("Profile"), path: "/account", icon: ProfileIcon },
    security: { title: t("Security"), path: "/account/security", icon: SecurityIcon },
    sessions: { title: t("Sessions"), path: "/account/sessions", icon: SessionsIcon },
    tokens: { title: t("API tokens"), path: "/account/tokens", icon: TokenIcon },
    appearance: { title: t("Appearance"), path: "/account/appearance", icon: AppearanceIcon },
  };
}

export const accountPath = (key: AccountKey) => accountSections()[key].path;
