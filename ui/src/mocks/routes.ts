import { useParams } from "react-router";
import type { ShellHeader } from "../pages/Shell";
import { plausible, servers, supabase } from "./data";
import { organizationPaths, type Paths } from "./paths";

export type { Paths };

export function usePaths(): Paths {
  const { organization } = useParams();
  return organizationPaths(organization ? `/${organization}` : "");
}

const places: [string, string][] = [
  ["Overview", ""],
  ["Services", "/services"],
  ["Deployments", "/deployments"],
  ["Logs", "/logs"],
  ["Domains", "/domains"],
  ["Environment", "/environment"],
  ["Backups", "/backups"],
  ["Settings", "/settings"],
];

/**
 * An app of one service has no Services tab.
 */
export function appHeader(paths: Paths, app: { slug: string; name: string; services?: unknown[] }, tab: string): ShellHeader {
  const base = paths.app(app.slug);
  const tabs = places
    .filter(([label]) => label !== "Services" || (app.services?.length ?? 2) > 1)
    .map(([label, path]) => ({ label, to: base + path }));
  return {
    scope: { name: app.name, to: base },
    sites: [plausible, supabase].map((a) => ({ name: a.name, to: paths.app(a.slug) })),
    servers: servers.map((s) => ({ name: s.name, to: paths.servers })),
    tabs,
    tabsLabel: "App",
    current: tabs.find((t) => t.label === tab)?.to,
  };
}
