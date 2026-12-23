import { t } from "../../lang/index.ts";
import { limits } from "../../limits.gen.ts";

export type ServerErrors = { name?: string };

export function checkServerName(name: string): ServerErrors {
  if (!name) return { name: t("server|Enter a name.") };
  if ([...name].length > limits.serverNameMax) return { name: t("Use at most {max} characters.", { max: limits.serverNameMax }) };
  if (!/^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/.test(name))
    return { name: t("Use lower-case letters, digits and hyphens, starting and ending with a letter or digit.") };
  return {};
}

/**
 * defaultServerName is a valid name no server in taken has, after the
 * region: fsn1-1, then fsn1-2.
 */
export function defaultServerName(region: string, taken: ReadonlySet<string>) {
  const base =
    region
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .replace(/^-+|-+$/g, "") || "server";
  for (let n = 1; ; n++) {
    const suffix = `-${n}`;
    const name = base.slice(0, limits.serverNameMax - suffix.length).replace(/-+$/, "") + suffix;
    if (!taken.has(name)) return name;
  }
}

export type BroughtServerErrors = { name?: string; address?: string; sshPort?: string };

export function checkAddress(address: string): string | undefined {
  if (!address || isIPv4(address) || isIPv6(address)) return undefined;
  return t("Enter an IPv4 or IPv6 address, such as 203.0.113.10.");
}

function isIPv4(s: string) {
  const parts = s.split(".");
  return parts.length === 4 && parts.every((p) => /^(0|[1-9]\d{0,2})$/.test(p) && Number(p) <= 255);
}

function isIPv6(s: string) {
  if (!s.includes(":") || !/^[0-9a-fA-F:.]+$/.test(s)) return false;
  try {
    new URL(`http://[${s}]/`);
    return true;
  } catch {
    return false;
  }
}

export function checkPort(port: string): string | undefined {
  if (!port) return t("Enter a port.");
  if (!/^\d+$/.test(port) || Number(port) < 1 || Number(port) > 65535) return t("Use a port from {min} to {max}.", { min: 1, max: 65535 });
  return undefined;
}
