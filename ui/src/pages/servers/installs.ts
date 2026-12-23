import type { AgentInstall } from "../../api.ts";

const installs = new Map<string, AgentInstall>();

export function rememberInstall(serverId: string, install: AgentInstall) {
  installs.set(serverId, install);
}

export function rememberedInstall(serverId: string): AgentInstall | undefined {
  return installs.get(serverId);
}

export function forgetInstall(serverId: string) {
  installs.delete(serverId);
}
