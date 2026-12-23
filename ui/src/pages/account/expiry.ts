import type { AccessToken } from "../../api.ts";
import { t } from "../../lang/index.ts";

export type Expiry = "30d" | "90d" | "1y" | "never";

export const defaultExpiry: Expiry = "90d";

export const expiryOrder: Expiry[] = ["30d", "90d", "1y", "never"];

export function expiryLabel(e: Expiry): string {
  switch (e) {
    case "30d":
      return t("30 days");
    case "90d":
      return t("90 days");
    case "1y":
      return t("1 year");
    case "never":
      return t("No expiry");
  }
}

export function expiryDate(e: Expiry, now: Date): Date | undefined {
  const d = new Date(now);
  switch (e) {
    case "30d":
      d.setDate(d.getDate() + 30);
      return d;
    case "90d":
      d.setDate(d.getDate() + 90);
      return d;
    case "1y":
      d.setFullYear(d.getFullYear() + 1);
      return d;
    case "never":
      return undefined;
  }
}

const soonDays = 14;

export type TokenState = "expired" | "soon" | "fine";

export function tokenState(token: Pick<AccessToken, "expiresAt">, now: Date): TokenState {
  if (!token.expiresAt) return "fine";
  const left = new Date(token.expiresAt).getTime() - now.getTime();
  if (left <= 0) return "expired";
  return left < soonDays * 86_400_000 ? "soon" : "fine";
}
