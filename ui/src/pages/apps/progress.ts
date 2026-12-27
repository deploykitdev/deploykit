import type { App, AppProblem, ContainerState, Deployment } from "../../api.ts";
import type { StepState } from "../../components/Pipeline.tsx";
import { t } from "../../lang/index.ts";
import { allReady, containerStatus, isServing, isSettled, mayStillComeUp, reportsCurrent, type AppStatus } from "./status.ts";

export type ProgressStep = { name: string; state: StepState; note?: string };

export function isComingUp(app: App): boolean {
  return app.want === "running" && !isSettled(app);
}

export function awayText(app: App): string {
  if (app.want === "removed") return t("The app is removed once the server is connected again.");
  if (app.want === "stopped" && app.state?.phase !== "stopped") return t("The app stops once the server is connected.");
  if (app.want === "running" && !reportsCurrent(app) && isServing(app)) return t("The new deployment starts once the server is connected. Until then the app keeps running as it is.");
  if (app.want === "running" && (!reportsCurrent(app) || app.state?.phase === "stopped")) return t("The app starts once the server is connected.");
  return t("This page shows what it last reported. Apps keep running without deploykit, and changes wait until the server is back.");
}

export function progressTitle(app: App, deployment: Deployment | undefined): string {
  if (deployment?.status !== "in_progress") return t("Starting");
  return deployment.createdAt === app.createdAt ? t("Installing") : t("Deploying");
}

export function progressSteps(app: App): ProgressStep[] {
  const download = t("Download its images");
  const start = t("Start its services");
  if (!app.state || !reportsCurrent(app)) {
    return [
      { name: download, state: "waiting" },
      { name: start, state: "waiting" },
    ];
  }
  const { phase, containers } = app.state;
  if (phase === "pulling") {
    return [
      { name: download, state: "running" },
      { name: start, state: "waiting" },
    ];
  }
  const ready = containers.filter((c) => c.ready).length;
  return [
    { name: download, state: "done" },
    { name: start, state: "running", note: containers.length > 1 ? t("{ready} of {total} ready", { ready, total: containers.length }) : undefined },
  ];
}

export type Trouble = { status: "error" | "warning"; title: string; text: string; output?: string; canTryAgain: boolean; portTaken?: boolean };

const isOutage = (problem: AppProblem) => problem.code === "no_engine" || problem.code === "no_record";

export function trouble(app: App): Trouble | undefined {
  if (!app.state || !reportsCurrent(app)) return undefined;
  const { phase, problem, wentBackTo } = app.state;
  const stuckOnItsWayDown = app.want !== "running" && (phase === "running" || phase === "stopped" || phase === "removing");
  if (problem && (isOutage(problem) || stuckOnItsWayDown)) {
    return { status: "warning", title: t("The server can't act on it right now"), text: `${problem.message} ${t("deploykit keeps trying.")}`, output: problem.output, canTryAgain: false };
  }
  if (app.want !== "running") return undefined;
  if (phase === "failed") {
    const text = problem?.message ?? "";
    const portTaken = problem?.code === "port_taken";
    if (wentBackTo?.length) {
      return {
        status: "warning",
        title: t("The new deployment couldn't start"),
        text: `${text} ${allReady(wentBackTo) ? t("The previous one is still running.") : t("deploykit is bringing the previous one back.")}`,
        output: problem?.output,
        canTryAgain: true,
        portTaken,
      };
    }
    if (mayStillComeUp(app.state.containers)) {
      return {
        status: "warning",
        title: t("{name} is taking longer than usual", { name: app.name }),
        text: `${text} ${t("It was left running and may still get ready.")}`.trim(),
        output: problem?.output,
        canTryAgain: true,
        portTaken,
      };
    }
    return { status: "error", title: t("{name} couldn't start", { name: app.name }), text, output: problem?.output, canTryAgain: true, portTaken };
  }
  if (!problem) return undefined;
  const title = phase === "degraded" ? t("Part of it isn't working") : phase === "pulling" ? t("The download is being tried again") : t("Something is holding it up");
  return { status: "warning", title, text: problem.message, output: problem.output, canTryAgain: false };
}

export function failedContainerStatus(c: ContainerState): AppStatus {
  return c.status === "waiting" || c.status === "created" ? { kind: "stopped", label: t("Not started") } : containerStatus(c);
}
