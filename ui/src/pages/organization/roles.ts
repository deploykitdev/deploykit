import type { Member, Role } from "../../api.ts";
import { t } from "../../lang/index.ts";

const rank: Record<Role, number> = { owner: 3, admin: 2, member: 1 };

export const roleOrder: Role[] = ["owner", "admin", "member"];

function atLeast(role: Role, other: Role) {
  return rank[role] >= rank[other];
}

export function canChangeOrganization(role: Role) {
  return atLeast(role, "admin");
}

export function canChangeConnections(role: Role) {
  return atLeast(role, "admin");
}

export function canChangeServers(role: Role) {
  return atLeast(role, "admin");
}

export function canRemoveApps(role: Role) {
  return atLeast(role, "admin");
}

export function canChangeMember(actor: Pick<Member, "role">, target: Pick<Member, "role">, to: Role) {
  if (!atLeast(actor.role, "admin")) return false;
  const touchesOwner = target.role === "owner" || to === "owner";
  return !touchesOwner || actor.role === "owner";
}

export function canRemoveMember(actor: Pick<Member, "id" | "role">, target: Pick<Member, "id" | "role">) {
  if (actor.id === target.id) return true;
  if (!atLeast(actor.role, "admin")) return false;
  return target.role !== "owner" || actor.role === "owner";
}

export function roles(): Record<Role, { label: string; can: string }> {
  return {
    owner: { label: t("role|Owner"), can: t("Everything, including other owners") },
    admin: { label: t("role|Admin"), can: t("Settings and members, but not owners") },
    member: { label: t("role|Member"), can: t("Apps and servers") },
  };
}
