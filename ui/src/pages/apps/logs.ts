import type { AppLogLine } from "../../api.ts";

export const maxKeptLines = 1000;

const same = (line: AppLogLine) => JSON.stringify([line.time, line.container, line.text]);

export function addLines(kept: AppLogLine[], next: AppLogLine[]): AppLogLine[] {
  const known = new Set(kept.map(same));
  const added = next.filter((line) => !known.has(same(line)));
  if (added.length === 0) return kept;
  return [...kept, ...added].sort((a, b) => Date.parse(a.time) - Date.parse(b.time)).slice(-maxKeptLines);
}

const lateLinesMs = 5000;

export function readFrom(kept: AppLogLine[]): string | undefined {
  const last = kept.at(-1);
  return last && new Date(Date.parse(last.time) - lateLinesMs).toISOString();
}

const ansiEscapes = /\u001b(?:\[[0-?]*[ -/]*[@-~]|\][^\u0007\u001b]*(?:\u0007|\u001b\\)?|[ -/]*[0-~])/g;
const controlsButTabAndNewline = /[\u0000-\u0008\u000b-\u001f\u007f-\u009f]/g;

export function plainText(output: string): string {
  return output.replace(ansiEscapes, "").replace(controlsButTabAndNewline, "");
}
