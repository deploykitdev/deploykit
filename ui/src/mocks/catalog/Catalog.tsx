import { useState } from "react";
import { Link as RouterLink } from "react-router";
import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { cx } from "../../components/cx";
import { EmptyState } from "../../components/EmptyState";
import { SearchIcon } from "../../components/icons";
import { Input } from "../../components/Input";
import { PageHeader } from "../../components/PageHeader";
import type { Category, Template } from "../data";
import { usePaths } from "../routes";
import { catalog, formatMemory, installed, isSourceAvailable } from "./data";
import { ComposeIcon, ImageIcon } from "./icons";
import { AppLogo } from "../../components/AppLogo";
import { MarkLegend, Page, ServiceMarks, servicesWord } from "./parts";

type Filter = "All" | "Installed" | Category;

const categories = [...new Set(catalog.map((t) => t.category))].sort() as Category[];
const matches = (t: Template, f: Filter) => f === "All" || (f === "Installed" ? !!installed(t) : t.category === f);
const count = (f: Filter) => catalog.filter((t) => matches(t, f)).length;

export function CatalogPage() {
  const [filter, setFilter] = useState<Filter>("All");
  const [query, setQuery] = useState("");
  const q = query.trim().toLowerCase();
  const shown = catalog.filter((t) => matches(t, filter) && `${t.name} ${t.tagline} ${t.category}`.toLowerCase().includes(q));
  const clear = () => {
    setQuery("");
    setFilter("All");
  };

  return (
    <Page tab="Catalog">
      <PageHeader title="Catalog" facts={["Open-source apps, ready to run on your own servers", `${catalog.length} apps`]} />
      <div className="mt-8 grid grid-cols-[208px_minmax(0,1fr)] items-start gap-10 max-lg:grid-cols-1">
        <nav aria-label="Categories" className="sticky top-6 flex flex-col gap-6 max-lg:static">
          <CategoryList label="Browse" items={["All", "Installed"]} value={filter} onChange={setFilter} />
          <CategoryList label="Categories" items={categories} value={filter} onChange={setFilter} />
        </nav>
        <div>
          <div className="flex items-center justify-between gap-4">
            <Input
              icon={SearchIcon}
              aria-label="Search the catalog"
              placeholder="Search apps"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              className="w-80"
            />
            <MarkLegend />
          </div>
          {shown.length === 0 ? (
            <div className="mt-6 rounded-lg border border-line bg-surface">
              <EmptyState icon={SearchIcon} title="No app matches" actions={<Button onClick={clear}>Clear search</Button>}>
                You can still run it from its Docker image or Compose file.
              </EmptyState>
            </div>
          ) : (
            <ul className="mt-6 grid grid-cols-3 gap-4 max-xl:grid-cols-2 max-sm:grid-cols-1">
              {shown.map((t) => (
                <li key={t.slug} className="flex">
                  <TemplateCard template={t} />
                </li>
              ))}
              {filter === "All" && !q && (
                <li className="flex">
                  <OwnCard />
                </li>
              )}
            </ul>
          )}
        </div>
      </div>
    </Page>
  );
}

function CategoryList<T extends Filter>({ label, items, value, onChange }: { label: string; items: T[]; value: Filter; onChange: (f: T) => void }) {
  return (
    <div>
      <p className="px-2.5 text-xs font-medium text-muted">{label}</p>
      <ul className="mt-2 flex flex-col gap-px">
        {items.map((item) => {
          const active = value === item;
          return (
            <li key={item}>
              <button
                type="button"
                aria-pressed={active}
                onClick={() => onChange(item)}
                className={cx(
                  "focus-ring flex h-8 w-full items-center justify-between rounded-md px-2.5 text-ui transition-colors duration-100 ease-out",
                  active ? "bg-hover font-medium text-fg" : "text-muted hover:bg-hover hover:text-fg",
                )}
              >
                {item}
                <span className={cx("tabular-nums text-xs", active ? "text-muted" : "text-subtle")}>{count(item)}</span>
              </button>
            </li>
          );
        })}
      </ul>
    </div>
  );
}

const card =
  "focus-ring group flex w-full flex-col rounded-lg border border-line bg-surface shadow-e1 transition-[border-color,box-shadow] duration-100 ease-out hover:border-check hover:shadow-e2";

function TemplateCard({ template: t }: { template: Template }) {
  const paths = usePaths();
  const app = installed(t);
  return (
    <RouterLink to={paths.install} className={card}>
      <div className="flex items-start gap-3 px-4 pt-4">
        <AppLogo name={t.name} template={t.slug} size="lg" />
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2">
            <span className="truncate text-sm font-semibold">{t.name}</span>
            {app && <Badge>Installed</Badge>}
          </div>
          <span className="block truncate text-xs text-muted" title={t.license}>
            {t.category} · {isSourceAvailable(t) ? "Source available" : t.license}
          </span>
        </div>
      </div>
      <p className="mt-3 line-clamp-2 min-h-10 px-4 text-ui text-muted">{t.tagline}</p>
      <div className="mt-4 flex items-center gap-2 border-t border-line px-4 py-3 text-xs text-muted">
        <ServiceMarks services={t.services} />
        <span className="whitespace-nowrap text-fg">{servicesWord(t.services.length)}</span>
        <span aria-hidden>·</span>
        <span className="whitespace-nowrap">{formatMemory(t.minMemoryMB)} memory</span>
      </div>
    </RouterLink>
  );
}

function OwnCard() {
  const paths = usePaths();
  return (
    <RouterLink
      to={paths.newApp}
      className="focus-ring flex w-full flex-col justify-center gap-3 rounded-lg border border-dashed border-control px-4 py-5 text-muted transition-colors duration-100 ease-out hover:border-check hover:text-fg"
    >
      <span className="flex items-center gap-2 text-muted">
        <ImageIcon aria-hidden className="size-4" />
        <ComposeIcon aria-hidden className="size-4" />
      </span>
      <span className="text-sm font-semibold text-fg">Run something else</span>
      <span className="text-ui">Any Docker image or Compose file, on the same servers.</span>
    </RouterLink>
  );
}
