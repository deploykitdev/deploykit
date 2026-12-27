import { useState, type ReactNode } from "react";
import { Link as RouterLink } from "react-router";
import { AppLogo } from "../../components/AppLogo";
import { BackLink } from "../../components/BackLink";
import { Card, CardFooter, CardHeader } from "../../components/Card";
import { OpenIcon, RepositoryIcon, SearchIcon, type Icon } from "../../components/icons";
import { Input } from "../../components/Input";
import { Link, LinkButton } from "../../components/Link";
import { PageHeader } from "../../components/PageHeader";
import { MarkLegend, ServiceMarks } from "../../components/ServiceMark";
import type { Template } from "../data";
import { usePaths } from "../routes";
import { byRoom, catalog, formatMemory, installed, standing } from "./data";
import { ComposeIcon, ImageIcon } from "./icons";
import { MemoryTrack } from "./parts";

const notInstalled = catalog.filter((t) => !installed(t));

const own: { icon: Icon; title: string; description: string; example: ReactNode }[] = [
  { icon: RepositoryIcon, title: "Git repository", description: "Builds your Dockerfile on every push.", example: "northwind/storefront" },
  { icon: ImageIcon, title: "Docker image", description: "Runs a ready-built image from any registry.", example: "metabase/metabase:v0.55.4" },
  { icon: ComposeIcon, title: "Compose file", description: "Runs every service in the file as one app.", example: "compose.yaml" },
];

export function NewAppPage() {
  const paths = usePaths();
  const [query, setQuery] = useState("");
  const q = query.trim().toLowerCase();
  const shown = q ? catalog.filter((t) => `${t.name} ${t.tagline} ${t.category}`.toLowerCase().includes(q)) : notInstalled;

  return (
    <>
      <PageHeader back={<BackLink to={paths.apps}>Apps</BackLink>} title="What do you want to run?" facts={["Pick one, then choose a server and a domain for it"]} />
      <div className="mt-6 grid gap-6 lg:grid-cols-[minmax(0,1fr)_400px]">
        <Card className="flex flex-col">
          <CardHeader title="An app from the catalog">
            <Link variant="card" to={paths.catalog}>
              Browse all {catalog.length}
            </Link>
          </CardHeader>
          <div className="border-b border-line px-5 py-3">
            <Input icon={SearchIcon} aria-label="Search the catalog" placeholder="Search apps" value={query} onChange={(e) => setQuery(e.target.value)} />
          </div>
          {shown.length > 0 ? (
            <ul className="grid flex-1 auto-rows-fr gap-px overflow-hidden bg-line sm:grid-cols-2">
              {shown.map((t) => (
                <TemplateCell key={t.slug} template={t} />
              ))}
              {shown.length % 2 === 1 && <li aria-hidden className="bg-surface max-sm:hidden" />}
            </ul>
          ) : (
            <p className="flex-1 px-5 py-8 text-center text-ui text-muted">
              No app matches “{query.trim()}”. <LinkButton onClick={() => setQuery("")}>Clear search</LinkButton>
            </p>
          )}
          <CardFooter note={q ? `${shown.length} of ${catalog.length} apps` : `${shown.length} apps you don't run yet`}>
            <MarkLegend />
          </CardFooter>
        </Card>

        <div className="flex flex-col gap-6">
          <Card>
            <CardHeader title="Something of your own" />
            {own.map((source) => (
              <SourceRow key={source.title} {...source} />
            ))}
          </Card>
          <Card>
            <CardHeader title="Room on your servers">Free memory</CardHeader>
            {byRoom.map((server) => (
              <div key={server.name} className="flex h-11 items-center gap-3 border-line px-5 text-ui [&+&]:border-t">
                <span className="w-24 shrink-0 truncate font-mono">{server.name}</span>
                <MemoryTrack server={server} className="min-w-0 flex-1" />
                <span className="w-28 shrink-0 text-right text-muted">
                  <span className="text-fg">{formatMemory(server.memoryMB - server.memoryUsedMB)}</span> of {formatMemory(server.memoryMB)}
                </span>
              </div>
            ))}
          </Card>
        </div>
      </div>
    </>
  );
}

function TemplateCell({ template: t }: { template: Template }) {
  const paths = usePaths();
  return (
    <li className="bg-surface">
      <RouterLink
        to={paths.catalog}
        className="flex h-full min-h-18 items-center gap-3 px-5 transition-colors duration-100 ease-out hover:bg-row-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus"
      >
        <AppLogo name={t.name} />
        <span className="min-w-0 flex-1">
          <span className="flex items-center gap-3">
            <span className="min-w-0 flex-1 truncate text-sm font-medium">{t.name}</span>
            <ServiceMarks services={t.services.map(standing)} />
            <span className="sr-only">{t.services.length === 1 ? "1 service" : `${t.services.length} services`}</span>
            <span className="w-13 shrink-0 text-right whitespace-nowrap text-xs text-muted">{formatMemory(t.minMemoryMB)}</span>
          </span>
          <span className="mt-0.5 line-clamp-2 text-xs text-pretty text-muted">{t.tagline}</span>
        </span>
      </RouterLink>
    </li>
  );
}

function SourceRow({ icon: Icon, title, description, example }: (typeof own)[number]) {
  return (
    <RouterLink
      to={`#${title}`}
      className="flex items-start gap-3 border-line px-5 py-4 transition-colors duration-100 ease-out last:rounded-b-[7px] hover:bg-row-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus [&+&]:border-t"
    >
      <span className="flex size-8 shrink-0 items-center justify-center rounded-md border border-line bg-inset">
        <Icon aria-hidden className="size-4 text-muted" />
      </span>
      <span className="min-w-0 flex-1">
        <span className="block text-sm font-medium">{title}</span>
        <span className="mt-0.5 block text-ui text-muted">{description}</span>
        <span className="mt-2 block truncate font-mono text-xs text-muted">{example}</span>
      </span>
      <OpenIcon aria-hidden className="mt-[3px] size-3.5 shrink-0 text-muted" />
    </RouterLink>
  );
}
