import type { App, Server } from "../../api.ts";
import type { StatusKind } from "../../components/StatusLabel.tsx";
import { appStatus, domainAddress, isSettled } from "./status.ts";

type AppServer = Pick<Server, "connected">;

const problemOrder: StatusKind[] = ["unreachable", "error", "warning"];

export function hasProblem(app: App, server: AppServer | undefined): boolean {
  return problemOrder.includes(appStatus(app, server).kind);
}

export function problemReason(app: App, server: AppServer | undefined): string | undefined {
  if (server && !server.connected) return undefined;
  if (app.sendProblem) return app.sendProblem.message;
  return hasProblem(app, server) ? app.state?.problem?.message : undefined;
}

export function problemsFirst(apps: App[], serverOf: (app: App) => AppServer | undefined): App[] {
  const rank = (app: App) => {
    const at = problemOrder.indexOf(appStatus(app, serverOf(app)).kind);
    return at < 0 ? problemOrder.length : at;
  };
  return [...apps].sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name, undefined, { sensitivity: "base", numeric: true }));
}

export function matchesApp(app: App, query: string): boolean {
  const text = [app.name, ...app.domains.map(domainAddress)].join(" ").toLowerCase();
  return query
    .toLowerCase()
    .split(/\s+/)
    .every((word) => text.includes(word));
}

const changingPollMs = 3000;
const settledPollMs = 15_000;

export function nextPoll(apps: App[]): number {
  return apps.every(isSettled) ? settledPollMs : changingPollMs;
}
