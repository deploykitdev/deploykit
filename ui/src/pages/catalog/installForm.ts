import type { App, AppInstall, Server, ServerMetrics, Template, TemplateQuestion, TemplateVariable } from "../../api.ts";
import { t } from "../../lang/index.ts";
import { limits } from "../../limits.gen.ts";
import { checkAddresses, domainPortKey, hostKey, portKey, toAddresses, type FormValues } from "../apps/addresses.ts";
import type { AppStatus } from "../apps/status.ts";
import { defaultSSHPort, enrolled } from "../servers/agent.ts";
import { reportOf } from "../servers/baseline.ts";
import { serverStatus } from "../servers/status.ts";

export type Question = TemplateVariable & { ask: TemplateQuestion };

export const answerKey = (v: Pick<TemplateVariable, "name">) => `answers.${v.name}`;

export function questionsOf(app: Pick<Template, "variables">): Question[] {
  return (app.variables ?? []).filter((v): v is Question => !!v.ask);
}

export function installKeys(app: Template): string[] {
  return [
    "serverId",
    "name",
    ...(app.domains ?? []).flatMap((d) => [hostKey(d), domainPortKey(d)]),
    ...(app.ports ?? []).map(portKey),
    ...questionsOf(app).map(answerKey),
  ];
}

export type ServerRoom = { server: Server; free?: number; total?: number };

export function freeMemory(reading: Pick<ServerMetrics, "memoryTotal" | "memoryUsed"> | undefined) {
  return reading ? Math.max(0, reading.memoryTotal - reading.memoryUsed) : undefined;
}

export function serverRooms(servers: Server[], readings: Record<string, ServerMetrics | undefined>): ServerRoom[] {
  const rooms = servers.map((server) => ({ server, free: freeMemory(readings[server.id]), total: readings[server.id]?.memoryTotal }));
  const rank = (r: ServerRoom) => (enrolled(r.server) ? (r.free ?? -1) : -2);
  return rooms.sort((a, b) => rank(b) - rank(a));
}

export function defaultServer(rooms: ServerRoom[]): Server | undefined {
  const usable = rooms.map((r) => r.server).filter(enrolled);
  return usable.find((s) => !installNote(s, new Date())) ?? usable[0];
}

export function installNote(s: Server, now: Date): AppStatus | undefined {
  if (!enrolled(s) || !s.connected) return serverStatus(s, now);
  switch (reportOf(s, "docker")?.state) {
    case "fixing":
    case "waiting":
      return { kind: "running", label: t("Setting up Docker") };
    case "failed":
      return { kind: "error", label: t("Docker failed") };
    case "unsupported":
      return { kind: "warning", label: t("Can't set up Docker") };
    default:
      return undefined;
  }
}

const maxPort = 65535;

function freePort(from: number, isTaken: (port: number) => boolean): number {
  let port = from;
  while (isTaken(port)) port = port < maxPort ? port + 1 : 1024;
  return port;
}

function portsInUse(server: Server | undefined, apps: App[]): string[] {
  if (!server) return [];
  const here = apps.filter((a) => a.serverId === server.id);
  return [
    `tcp/${server.sshPort ?? defaultSSHPort}`,
    ...(server.listenPort ? [`tcp/${server.listenPort}`] : []),
    ...here.flatMap((a) => a.domains.flatMap((d) => (d.hostPort ? [`tcp/${d.hostPort}`] : []))),
    ...here.flatMap((a) => a.ports.map((p) => `${p.protocol}/${p.hostPort}`)),
  ];
}

function freeName(name: string, apps: App[]): string {
  const taken = new Set(apps.map((a) => a.name));
  let free = name;
  for (let n = 2; taken.has(free); n++) free = `${name} ${n}`;
  return free;
}

export function fillIn(app: Template, server: Server | undefined, apps: App[], typed: FormValues): FormValues {
  const domains = app.domains ?? [];
  const ports = app.ports ?? [];
  const taken = new Set(portsInUse(server, apps));
  for (const d of domains) taken.add(`tcp/${typed[domainPortKey(d)]}`);
  for (const p of ports) taken.add(`${p.protocol}/${p.fixed ? p.port : typed[portKey(p)]}`);
  const claim = (protocol: string, from: number) => {
    const port = freePort(from, (n) => taken.has(`${protocol}/${n}`));
    taken.add(`${protocol}/${port}`);
    return String(port);
  };

  const values: FormValues = { serverId: server?.id ?? "", name: typed.name ?? freeName(app.name, apps) };
  for (const d of domains) {
    values[hostKey(d)] = typed[hostKey(d)] ?? server?.ipv4 ?? server?.ipv6 ?? "";
    values[domainPortKey(d)] = typed[domainPortKey(d)] ?? claim("tcp", d.port < 1024 ? 8080 : d.port);
  }
  for (const p of ports) {
    values[portKey(p)] = p.fixed ? String(p.port) : (typed[portKey(p)] ?? claim(p.protocol, p.prefer ?? p.port));
  }
  for (const v of questionsOf(app)) values[answerKey(v)] = typed[answerKey(v)] ?? v.ask.default ?? "";
  return values;
}

export function checkAppName(name: string): string | undefined {
  if (!name.trim()) return t("app|Enter a name.");
  if ([...name.trim()].length > limits.appNameMax) return t("Use at most {max} characters.", { max: limits.appNameMax });
  return undefined;
}

export function checkAnswer(q: Pick<TemplateQuestion, "type" | "optional" | "default" | "options">, value: string): string | undefined {
  if (!value) {
    if (q.optional || q.default) return undefined;
    return q.options ? t("Choose one of the options.") : t("Fill this in.");
  }
  if (q.type === "email" && !/^\S+@[^\s@]+$/.test(value)) return t("Enter an email address, such as you@example.com.");
  if (q.type === "number" && !/^-?[0-9]+(\.[0-9]+)?$/.test(value)) return t("Enter a number.");
  return undefined;
}

export function checkInstall(app: Template, values: FormValues): Record<string, string> {
  const found: Record<string, string | undefined> = {
    serverId: values.serverId ? undefined : t("Choose a server."),
    name: checkAppName(values.name),
    ...checkAddresses({ domains: app.domains ?? [], ports: app.ports ?? [] }, values),
  };
  for (const v of questionsOf(app)) found[answerKey(v)] = checkAnswer(v.ask, values[answerKey(v)]);
  return Object.fromEntries(Object.entries(found).filter((e): e is [string, string] => !!e[1]));
}

export function toInstall(app: Template, values: FormValues): AppInstall {
  return {
    serverId: values.serverId,
    template: app.slug,
    name: values.name.trim(),
    ...toAddresses({ domains: app.domains ?? [], ports: app.ports ?? [] }, values),
    answers: Object.fromEntries(questionsOf(app).flatMap((v) => (values[answerKey(v)] ? [[v.name, values[answerKey(v)]]] : []))),
  };
}
