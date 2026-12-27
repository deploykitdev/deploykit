import type { App, AppInstall, AppPort, AppSettings, Deployment, Protocol } from "../../api.ts";
import { t } from "../../lang/index.ts";
import { checkPort } from "../servers/checks.ts";
import { isServing, reportsCurrent, wentBack } from "./status.ts";

export type FormValues = Record<string, string>;

export type Addresses = Pick<AppInstall, "domains" | "ports">;

type Named = { name: string };
type AddressFields = { domains: Named[]; ports: (Named & { protocol: Protocol })[] };

export const hostKey = (d: Named) => `domains.${d.name}.host`;
export const domainPortKey = (d: Named) => `domains.${d.name}.hostPort`;
export const portKey = (p: Named) => `ports.${p.name}.hostPort`;

export function servesItsAddress(app: App): boolean {
  return isServing(app) && reportsCurrent(app) && !wentBack(app);
}

export function servedAddresses(app: App, deployments: Deployment[]): Addresses {
  if (servesItsAddress(app)) return app;
  const serving = wentBack(app) ? deployments.find((d) => d.status === "succeeded") : deployments.find((d) => d.id === app.state?.deploymentId);
  return serving ?? app;
}

export function changeablePorts(app: Pick<App, "ports">, { template }: Pick<AppSettings, "template">): AppPort[] {
  return app.ports.filter((p) => !template.ports.find((x) => x.name === p.name)?.fixed);
}

export function addressesOf({ domains, ports }: Addresses): FormValues {
  return Object.fromEntries([
    ...domains.flatMap((d) => [
      [hostKey(d), d.host],
      [domainPortKey(d), String(d.hostPort ?? "")],
    ]),
    ...ports.map((p) => [portKey(p), String(p.hostPort)]),
  ]);
}

export function checkAddresses({ domains, ports }: AddressFields, values: FormValues): Record<string, string> {
  const found = [
    ...domains.flatMap((d) => [
      [hostKey(d), values[hostKey(d)].trim() ? undefined : t("Enter the address people open.")],
      [domainPortKey(d), checkPort(values[domainPortKey(d)].trim())],
    ]),
    ...ports.map((p) => [portKey(p), checkPort(values[portKey(p)].trim())]),
  ];
  return Object.fromEntries(found.filter(([, problem]) => problem));
}

export function toAddresses({ domains, ports }: AddressFields, values: FormValues): Addresses {
  return {
    domains: domains.map((d) => ({ name: d.name, host: values[hostKey(d)], hostPort: Number(values[domainPortKey(d)]) })),
    ports: ports.map((p) => ({ name: p.name, protocol: p.protocol, hostPort: Number(values[portKey(p)]) })),
  };
}

const pastedAddress = /^(?:https?:\/\/)?(?:\[([^\]]+)\]|([^\s:/?#]+))(?::(\d+))?(?:[/?#].*)?$/;

export function splitAddress(typed: string): { host: string; port?: string } {
  const address = typed.trim().toLowerCase();
  const [, ipv6, name, port] = pastedAddress.exec(address) ?? [];
  return { host: ipv6 ?? name ?? address, port };
}

export function splitHost(d: Named, typed: FormValues): FormValues {
  const address = typed[hostKey(d)];
  if (!address?.trim()) return {};
  const { host, port } = splitAddress(address);
  return { [hostKey(d)]: host, ...(port && { [domainPortKey(d)]: port }) };
}
