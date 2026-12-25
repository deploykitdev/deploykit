import type { Job, PackageUpgrade, SSHKey, SSHLogin } from "../../api.ts";
import type { LogLine, LogTone } from "../../components/LogLines.tsx";
import type { StepState } from "../../components/Pipeline.tsx";

export function securityFirst(packages: PackageUpgrade[]): PackageUpgrade[] {
  return [...packages].sort((a, b) => Number(b.security) - Number(a.security) || a.name.localeCompare(b.name));
}

export function opensAShell(key: SSHKey) {
  return !key.oneCommand && !key.deploykit;
}

export function peoplesKeys(logins: SSHLogin[]): number {
  const fingerprints = logins.flatMap((login) => login.keys.filter(opensAShell).map((key) => key.fingerprint));
  return new Set(fingerprints).size;
}

const packageThatRestartsContainers = "docker-ce";

export function restartsApps(packages: PackageUpgrade[]) {
  return packages.some((p) => p.installed && p.name === packageThatRestartsContainers);
}

const listsLastMs = 7 * 24 * 60 * 60_000;

export function listsAreOld(checkedAt: string | undefined, now: Date) {
  return !checkedAt || now.getTime() - Date.parse(checkedAt) > listsLastMs;
}

export function stepState(job: Pick<Job, "state">): StepState {
  switch (job.state) {
    case "running":
      return "running";
    case "succeeded":
      return "done";
    default:
      return "failed";
  }
}

function toneOf(text: string): LogTone | undefined {
  if (text.startsWith("E: ")) return "error";
  if (text.startsWith("W: ")) return "warning";
  return undefined;
}

function asATerminalLeavesIt(line: string) {
  return line.split("\r").filter((part) => part !== "").at(-1) ?? "";
}

export function logLines(output: string): LogLine[] {
  const lines = output.split("\n");
  if (lines.at(-1) === "") lines.pop();
  return lines.map((line) => {
    const text = asATerminalLeavesIt(line);
    return { text, tone: toneOf(text) };
  });
}

export function troubles(lines: LogLine[]) {
  return lines.filter((line) => line.tone).length;
}

export const rebootTimeoutMs = 10 * 60_000;

export type Reboot = { askedAt: number; session?: string };

export function isRebooting(reboot: Reboot | null, server: { connected: boolean; connectedAt?: string } | undefined, now: number) {
  if (!reboot || !server || now - reboot.askedAt > rebootTimeoutMs) return false;
  return !server.connected || server.connectedAt === reboot.session;
}
