import type { AgentRelease, Carrier, CarrierStatus, Problem, Server } from "../../api.ts";
import { t } from "../../lang/index.ts";

export const agentGraceMs = 5 * 60_000;

export const listenPort = 8722;

export const defaultSSHPort = 22;

export function brought(s: Pick<Server, "connectionId">) {
  return !s.connectionId;
}

export function enrolled(s: Pick<Server, "status">) {
  return s.status === "ready";
}

export function agentOverdueSinceCreation(s: Pick<Server, "connectionId" | "status" | "createdAt">, now: Date) {
  return !brought(s) && s.status === "running" && now.getTime() - Date.parse(s.createdAt) > agentGraceMs;
}

export function offersInstall(s: Pick<Server, "connectionId" | "status" | "createdAt">, now: Date) {
  return s.status === "running" && (brought(s) || agentOverdueSinceCreation(s, now));
}

export function forgetting(s: Pick<Server, "connectionId" | "status">) {
  return brought(s) && s.status === "deleting";
}

export function semver(v: string | undefined): [number, number, number] | null {
  const m = v?.match(/^v?(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/);
  return m ? [Number(m[1]), Number(m[2]), Number(m[3])] : null;
}

export function olderVersion(a: string | undefined, b: string | undefined) {
  const x = semver(a);
  const y = semver(b);
  if (!a || !y) return false;
  if (!x) return true;
  for (let i = 0; i < 3; i++) {
    if (x[i] !== y[i]) return x[i] < y[i];
  }
  return false;
}

export function canUpgrade(s: Pick<Server, "connected" | "agentVersion">, release: AgentRelease | undefined) {
  return s.connected && olderVersion(s.agentVersion, release?.version);
}

export function upgradeFailed(s: Pick<Server, "agentVersion" | "failedAgentVersion">) {
  return olderVersion(s.agentVersion, s.failedAgentVersion);
}

export const carriers: Carrier[] = ["direct", "ssh", "listen"];

export function carrierName(c: Carrier): string {
  switch (c) {
    case "direct":
      return t("carrier|Direct");
    case "ssh":
      return t("carrier|SSH");
    case "listen":
      return t("carrier|Listen");
    default:
      return c;
  }
}

export function connectedOver(c: Carrier): string {
  switch (c) {
    case "direct":
      return t("Connected directly");
    case "ssh":
      return t("Connected over SSH");
    case "listen":
      return t("Connected on the agent's port");
    default:
      return c;
  }
}

export type CarrierState = "in-use" | "available" | "unavailable" | "off" | "unknown";

export type CarrierRow = { carrier: Carrier; state: CarrierState; port?: number; problem?: Problem };

export function carrierRows(s: Pick<Server, "ipv4" | "ipv6" | "sshPort" | "listenPort" | "connected" | "via" | "carriers">): CarrierRow[] {
  const address = Boolean(s.ipv4 || s.ipv6);
  return carriers.map((carrier) => {
    const port = carrier === "ssh" ? s.sshPort : carrier === "listen" ? s.listenPort : undefined;
    const known: CarrierStatus | undefined = s.carriers?.find((c) => c.carrier === carrier);
    if (s.connected && s.via === carrier) return { carrier, state: "in-use", port };
    if (carrier !== "direct" && (!address || !port)) return { carrier, state: "off" };
    if (!known) return { carrier, state: "unknown", port };
    return known.available ? { carrier, state: "available", port } : { carrier, state: "unavailable", port, problem: known.problem };
  });
}

export function uninstallCommand(agentUrl: string | undefined, origin: string) {
  const base = (agentUrl || origin).replace(/\/+$/, "");
  return `curl -fsSL ${base}/agent/v1/install.sh | sudo sh -s -- --uninstall`;
}
