import type { ReactNode } from "react";
import { ApiError, type Catalog, type Template, type User } from "../api";
import { screenOrganization } from "../mocks/data";
import { CatalogView } from "../pages/catalog/Catalog";
import { CatalogAppView } from "../pages/catalog/CatalogApp";
import { ShellView } from "../pages/Shell";

const org = screenOrganization.id;

const plausible: Template = {
  slug: "plausible",
  name: "Plausible",
  tagline: "Simple, privacy-friendly website analytics.",
  category: "analytics",
  categoryTitle: "Analytics",
  version: "3.2.2",
  license: "AGPL-3.0",
  logoUrl: "",
  recommendedMemory: 2 * 2 ** 30,
  links: { website: "https://plausible.io", source: "https://github.com/plausible/analytics" },
  readme: "Plausible shows how many people visit your site.\n\n## Good to know\n\n- Page views are kept in ClickHouse.",
  domains: [{ name: "web", service: "plausible", port: 8000 }],
  needs: [{ name: "db", engine: "postgres", version: "16", about: "Accounts, sites and goals" }],
  variables: [
    { name: "SECRET_KEY_BASE", generate: { kind: "base64" } },
    { name: "DISABLE_REGISTRATION", ask: { label: "Who can register", type: "text", default: "invite_only" } },
  ],
  services: [
    { name: "plausible", image: "ghcr.io/plausible/community-edition:v3.2.2", about: "The dashboard, and the script your sites load" },
    { name: "plausible_events_db", kind: "clickhouse", image: "clickhouse/clickhouse-server:24.12-alpine", about: "Every page view and event", mounts: [{ volume: "event-data", path: "/var/lib/clickhouse" }] },
  ],
  next: [{ title: "Create the first account", text: "Whoever registers first owns it." }],
};

const catalog: Catalog = { categories: [{ id: "analytics", title: "Analytics" }], templates: [plausible] };
const unreachable = new ApiError(409, "The app catalog couldn't be downloaded. deploykit tries again every minute.");

export function catalogScreens(user: User): Record<string, { page: ReactNode }> {
  const shell = (page: ReactNode) => ({
    page: (
      <ShellView organization={screenOrganization} user={user} current="/catalog">
        {page}
      </ShellView>
    ),
  });
  return {
    catalog: shell(<CatalogView organizationId={org} catalog={catalog} />),
    "catalog-loading": shell(<CatalogView organizationId={org} />),
    "catalog-no-match": shell(<CatalogView organizationId={org} catalog={catalog} query="wiki" />),
    "catalog-error": shell(<CatalogView organizationId={org} loadError={unreachable} />),
    "catalog-app": shell(<CatalogAppView organizationId={org} app={plausible} />),
    "catalog-app-loading": shell(<CatalogAppView organizationId={org} />),
    "catalog-app-missing": shell(<CatalogAppView organizationId={org} loadError={new ApiError(404, "The catalog has no app with this name.")} />),
  };
}
