import type { App, AppDomain, ContainerState, Server } from "../../api.ts";
import type { StatusKind } from "../../components/StatusLabel.tsx";
import { t } from "../../lang/index.ts";

export type AppStatus = { kind: StatusKind; label: string };

type AppServer = Pick<Server, "connected">;

export function domainAddress(d: AppDomain): string {
  if (!d.hostPort) return d.host;
  const host = d.host.includes(":") ? `[${d.host}]` : d.host;
  return `${host}:${d.hostPort}`;
}

export function domainUrl(d: AppDomain): string {
  return `${d.hostPort ? "http" : "https"}://${domainAddress(d)}`;
}

export function reportsCurrent(app: App): boolean {
  return app.state?.deploymentId === app.deploymentId;
}

export function isSettled(app: App): boolean {
  if (app.want === "removed" || !app.state || !reportsCurrent(app)) return false;
  const { phase } = app.state;
  return app.want === "stopped" ? phase === "stopped" : phase === "running" || phase === "degraded" || phase === "failed";
}

export function wentBack(app: App): boolean {
  return Boolean(app.state?.wentBackTo?.length);
}

export function allReady(containers: ContainerState[]): boolean {
  return containers.every((c) => c.ready);
}

export function mayStillComeUp(containers: ContainerState[]): boolean {
  const isUp = (c: ContainerState) => c.status === "starting" || c.status === "running" || c.status === "unhealthy";
  return !allReady(containers) && containers.every((c) => c.ready || (isUp(c) && !c.restarts));
}

export function appStatus(app: App, server: AppServer | undefined): AppStatus {
  if (server && !server.connected) return { kind: "unreachable", label: t("Server disconnected") };
  if (app.want === "removed") return { kind: "running", label: t("Removing") };
  if (app.sendProblem) return { kind: "warning", label: t("Can't be updated") };
  if (app.state?.problem?.code === "no_engine") return { kind: "warning", label: t("Docker not answering") };
  const phase = app.state?.phase;
  if (app.want === "stopped") return phase === "stopped" ? { kind: "stopped", label: t("Stopped") } : { kind: "running", label: t("Stopping") };
  if (!phase || !reportsCurrent(app)) return { kind: "queued", label: t("Waiting for the server") };
  switch (phase) {
    case "pulling":
      return { kind: "running", label: t("Downloading") };
    case "running":
      return { kind: "healthy", label: t("app|Running") };
    case "degraded":
      return { kind: "warning", label: t("Degraded") };
    case "failed":
      if (wentBack(app)) return { kind: "warning", label: t("Deploy failed") };
      return mayStillComeUp(app.state?.containers ?? []) ? { kind: "warning", label: t("Slow to start") } : { kind: "error", label: t("Failed") };
    default:
      return { kind: "running", label: t("Starting") };
  }
}

export function isServing(app: App): boolean {
  if (app.want !== "running" || !app.state) return false;
  const { phase, wentBackTo } = app.state;
  return phase === "running" || phase === "degraded" || (phase === "failed" && wentBack(app) && allReady(wentBackTo ?? []));
}

export function containerStatus(c: ContainerState): AppStatus {
  if (c.runOnce && c.ready) return { kind: "finished", label: t("container|Finished") };
  switch (c.status) {
    case "waiting":
    case "created":
      return { kind: "queued", label: t("Waiting") };
    case "starting":
      return { kind: "running", label: t("Starting") };
    case "healthy":
      return { kind: "healthy", label: t("container|Healthy") };
    case "running":
      return c.ready ? { kind: "healthy", label: t("container|Running") } : { kind: "running", label: c.runOnce ? t("container|Running") : t("Starting") };
    case "unhealthy":
      return { kind: "warning", label: t("Unhealthy") };
    case "restarting":
      return { kind: "warning", label: t("Restarting") };
    case "exited":
      return c.exitCode ? { kind: "error", label: t("Ended with code {code}", { code: c.exitCode }) } : { kind: "stopped", label: t("container|Stopped") };
  }
}
