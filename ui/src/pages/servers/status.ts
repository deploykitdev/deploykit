import type { Server, ServerStatus } from "../../api.ts";
import type { StatusKind } from "../../components/StatusLabel.tsx";
import { t } from "../../lang/index.ts";
import { agentGraceMs, agentOverdueSinceCreation, brought, upgradeFailed } from "./agent.ts";

export function serverStatus(s: Pick<Server, "status" | "connected" | "connectionId" | "createdAt">, now: Date): { kind: StatusKind; label: string } {
  switch (s.status) {
    case "creating":
      return { kind: "running", label: t("Creating") };
    case "starting":
      return { kind: "running", label: t("Starting") };
    case "running":
      if (brought(s)) return { kind: "queued", label: t("Waiting for the agent") };
      if (agentOverdueSinceCreation(s, now)) return { kind: "warning", label: t("Agent not connected") };
      return { kind: "running", label: t("Installing the agent") };
    case "ready":
      return s.connected ? { kind: "healthy", label: t("Ready") } : { kind: "unreachable", label: t("Disconnected") };
    case "failed":
      return { kind: "error", label: t("Failed") };
    case "deleting":
      return { kind: "running", label: t("Deleting") };
    default:
      // A status this dashboard is older than.
      return { kind: "queued", label: s.status };
  }
}

/** inProgress reports whether the API is still moving a server in this status on. */
export function inProgress(status: ServerStatus) {
  return status === "creating" || status === "starting" || status === "deleting";
}

export function awaitingAgent(s: Pick<Server, "status" | "connected">) {
  return s.status === "running" || (s.status === "ready" && !s.connected);
}

export function serverNote(s: Server, now: Date): string | undefined {
  if (s.problem) return s.problem.message;
  if (s.attempts > 0) {
    return t("{n, plural, one {# attempt} other {# attempts}} failed. Trying again.", { n: s.attempts });
  }
  if (agentOverdueSinceCreation(s, now)) return t("No agent within {n, plural, one {# minute} other {# minutes}} of creating it.", { n: agentGraceMs / 60_000 });
  if (s.status === "ready" && !s.connected) return t("deploykit keeps trying to reach its agent.");
  if (s.failedAgentVersion && upgradeFailed(s)) return t("Its agent couldn't be upgraded to {version}.", { version: s.failedAgentVersion });
  return undefined;
}
