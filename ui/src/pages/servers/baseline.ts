import type { BaselineItem, BaselineReport, Server } from "../../api.ts";
import type { StatusKind } from "../../components/StatusLabel.tsx";
import { formatClock } from "../../format.ts";
import { t } from "../../lang/index.ts";

type Kept = Pick<Server, "securityUpdates" | "baseline" | "connected">;

const items: BaselineItem[] = ["docker", "security_updates", "time_sync"];

export type BaselineRow = {
  item: BaselineItem;
  title: string;
  settled: boolean;
  supported: boolean;
  status: { kind: StatusKind; label: string };
  notes: string[];
  output?: string;
};

export function reportOf(s: Pick<Server, "baseline">, item: BaselineItem): BaselineReport | undefined {
  return s.baseline?.find((r) => r.item === item);
}

function wanted(s: Pick<Server, "securityUpdates">, item: BaselineItem) {
  return item !== "security_updates" || s.securityUpdates ? "on" : "off";
}

function followsSetting(s: Kept, report: BaselineReport) {
  return report.want === wanted(s, report.item);
}

export function isSettingUp(s: Kept): boolean {
  return s.connected && (s.baseline ?? []).some((r) => r.state === "fixing" || !followsSetting(s, r));
}

export function baselineRows(s: Kept, now: Date): BaselineRow[] {
  if (!s.baseline?.length) return [];
  return items.map((item) => ({ item, title: titleOf(item), supported: reportOf(s, item)?.state !== "unsupported", ...describe(s, reportOf(s, item) ?? notReached(s, item), now) }));
}

function notReached(s: Kept, item: BaselineItem): BaselineReport {
  return { item, want: wanted(s, item), state: "waiting", since: "" };
}

function titleOf(item: BaselineItem): string {
  switch (item) {
    case "docker":
      return t("Docker");
    case "security_updates":
      return t("Automatic security updates");
    case "time_sync":
      return t("Time sync");
  }
}

function describe(s: Kept, r: BaselineReport, now: Date): Omit<BaselineRow, "item" | "title" | "supported"> {
  const want = wanted(s, r.item);
  if (!followsSetting(s, r)) {
    return s.connected
      ? { settled: false, status: { kind: "running", label: settingUp(r.item, want) }, notes: [purpose(r.item, want)] }
      : { settled: false, status: { kind: "queued", label: t("Waiting") }, notes: [t("The server is told once its agent connects.")] };
  }
  switch (r.state) {
    case "ok":
      return { settled: true, status: inOrder(r.item, want), notes: [purpose(r.item, want)] };
    case "fixing":
      return { settled: false, status: { kind: "running", label: settingUp(r.item, want) }, notes: [purpose(r.item, want)] };
    case "waiting":
      return { settled: false, status: { kind: "queued", label: t("Waiting") }, notes: [t("Something else on the server has to finish first.")] };
    case "failed":
      return { settled: false, status: { kind: "error", label: t("Failed") }, notes: failureNotes(r, now), output: r.output };
    case "not_needed":
      return { settled: true, status: { kind: "stopped", label: t("Not needed") }, notes: [t("The machine this server runs on keeps its clock right.")] };
    default:
      return { settled: true, status: { kind: "stopped", label: t("Not supported") }, notes: [t("deploykit can't do this on the server's system, so it is up to you.")] };
  }
}

function inOrder(item: BaselineItem, want: "on" | "off"): BaselineRow["status"] {
  if (item === "docker") return { kind: "healthy", label: t("Running") };
  return want === "on" ? { kind: "healthy", label: t("setting|On") } : { kind: "stopped", label: t("setting|Off") };
}

function settingUp(item: BaselineItem, want: "on" | "off"): string {
  if (item === "docker") return t("Setting up");
  return want === "on" ? t("Turning on") : t("Turning off");
}

function purpose(item: BaselineItem, want: "on" | "off"): string {
  switch (item) {
    case "docker":
      return t("Runs the server's apps.");
    case "security_updates":
      return want === "on" ? t("The server installs them on its own, every day.") : t("Installing them is up to you.");
    case "time_sync":
      return t("Keeps the server's clock right.");
  }
}

function failureNotes(r: BaselineReport, now: Date): string[] {
  const next = r.nextAttemptAt ? new Date(r.nextAttemptAt) : undefined;
  return [
    ...(r.problem ? [r.problem.message] : []),
    next && next > now ? t("deploykit tries again at {time}.", { time: formatClock(next) }) : t("deploykit keeps trying."),
  ];
}

export function baselineFailures(s: Kept): string[] {
  return (s.baseline ?? []).filter((r) => r.state === "failed" && followsSetting(s, r)).map(failureTitle);
}

function failureTitle(r: BaselineReport): string {
  switch (r.item) {
    case "docker":
      return t("Couldn't keep Docker running");
    case "security_updates":
      return r.want === "on" ? t("Couldn't turn on security updates") : t("Couldn't turn off security updates");
    case "time_sync":
      return t("Couldn't turn on time sync");
  }
}
