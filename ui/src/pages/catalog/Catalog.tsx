import { useEffect, useRef, useState } from "react";
import { Link as RouterLink, useNavigate, useSearchParams } from "react-router";
import { api, ApiError, toApiError, type Catalog, type TemplateSummary } from "../../api";
import { Alert } from "../../components/Alert";
import { AppLogo } from "../../components/AppLogo";
import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { cx } from "../../components/cx";
import { EmptyState } from "../../components/EmptyState";
import { SearchIcon } from "../../components/icons";
import { Input } from "../../components/Input";
import { NamedServiceMarks } from "../../components/NamedServiceMarks";
import { PageHeader } from "../../components/PageHeader";
import { SectionNav } from "../../components/SectionNav";
import { MarkLegend } from "../../components/ServiceMark";
import { SkeletonGroup, SkeletonText } from "../../components/Skeleton";
import { locale, t } from "../../lang";
import { useOrganization } from "../organization/OrganizationLayout";
import { size, written } from "../servers/usage";
import { catalogSearch, databaseTitles, lastingServices, matchesSearch, servicesText } from "./template";

const tileClass = "flex w-full flex-col rounded-lg border border-line bg-surface shadow-e1";
const gridClass = "grid grid-cols-[minmax(0,1fr)] gap-4 sm:grid-cols-2 xl:grid-cols-3";

export type CatalogViewProps = {
  organizationId: string;
  catalog?: Catalog;
  loadError?: ApiError | null;
  onRetry?: () => void;
  category?: string;
  query?: string;
  onQuery?: (query: string) => void;
  onClear?: () => void;
};

export function CatalogView({ organizationId, catalog, loadError, onRetry, category = "", query = "", onQuery, onClear }: CatalogViewProps) {
  const path = `/${organizationId}/catalog`;
  return (
    <>
      <PageHeader title={t("Catalog")} facts={[t("Apps ready to run on your own servers"), catalog && t("{n, plural, one {# app} other {# apps}}", { n: catalog.templates.length })]} />
      {loadError ? (
        <Alert
          status="error"
          className="mt-6"
          title={t("Couldn't load the catalog")}
          action={
            <Button size="sm" onClick={onRetry}>
              {t("Try again")}
            </Button>
          }
        >
          {loadError.message}
        </Alert>
      ) : (
        <div className="mt-8 grid grid-cols-[minmax(0,1fr)] gap-x-10 gap-y-6 lg:grid-cols-[192px_minmax(0,1fr)]">
          {catalog ? <Categories catalog={catalog} category={category} query={query} path={path} /> : <div />}
          <div className="min-w-0">
            <div className="flex flex-wrap items-center justify-between gap-4">
              <Input
                icon={SearchIcon}
                aria-label={t("Search the catalog")}
                placeholder={t("Search apps")}
                value={query}
                onChange={(e) => onQuery?.(e.target.value)}
                className="w-full sm:w-70"
              />
              <MarkLegend />
            </div>
            <div className="mt-6">{catalog ? <Apps catalog={catalog} category={category} query={query} path={path} onClear={onClear} /> : <LoadingApps />}</div>
          </div>
        </div>
      )}
    </>
  );
}

function Categories({ catalog, category, query, path }: { catalog: Catalog; category: string; query: string; path: string }) {
  const count = (id: string) => catalog.templates.filter((app) => app.category === id).length;
  const to = (id: string) => path + catalogSearch(id, query);
  const sections = catalog.categories.map((c) => ({ label: c.title, to: to(c.id), count: count(c.id) })).filter((s) => s.count > 0);
  return <SectionNav aria-label={t("Categories")} current={to(category)} sections={[{ label: t("All apps"), to: to(""), count: catalog.templates.length }, ...sections]} />;
}

function Apps({ catalog, category, query, path, onClear }: { catalog: Catalog; category: string; query: string; path: string; onClear?: () => void }) {
  const titles = Object.fromEntries(catalog.categories.map((c) => [c.id, c.title]));
  const shown = catalog.templates.filter((app) => (!category || app.category === category) && matchesSearch(app, titles[app.category], query.trim()));
  if (shown.length === 0) {
    return (
      <Card>
        <EmptyState icon={SearchIcon} title={t("No app matches")} actions={<Button onClick={onClear}>{t("Show all apps")}</Button>}>
          {t("Try another word, or look through all the apps.")}
        </EmptyState>
      </Card>
    );
  }
  return (
    <ul className={gridClass}>
      {shown.map((app) => (
        <li key={app.slug} className="flex">
          <AppTile app={app} categoryTitle={titles[app.category]} to={`${path}/${app.slug}`} search={catalogSearch(category, query)} />
        </li>
      ))}
    </ul>
  );
}

function AppTile({ app, categoryTitle, to, search }: { app: TemplateSummary; categoryTitle: string; to: string; search: string }) {
  const databases = databaseTitles(app);
  const services = lastingServices(app);
  const link = useRef<HTMLAnchorElement>(null);
  return (
    <div className={cx(tileClass, "relative transition-[border-color,box-shadow] duration-100 ease-out hover:border-check hover:shadow-e2")}>
      <span className="flex items-start gap-3 px-4 pt-4">
        <AppLogo name={app.name} src={app.logoUrl} srcDark={app.logoDarkUrl} size="lg" />
        <span className="min-w-0 flex-1">
          <RouterLink
            ref={link}
            to={to}
            state={{ catalogSearch: search }}
            className="block text-sm font-semibold outline-none after:absolute after:-inset-px after:rounded-lg focus-visible:after:outline-2 focus-visible:after:outline-offset-2 focus-visible:after:outline-focus"
          >
            <span className="block truncate">{app.name}</span>
          </RouterLink>
          <span className="block truncate text-xs text-muted">{categoryTitle}</span>
        </span>
      </span>
      <span className="mt-3 line-clamp-2 min-h-10 px-4 text-ui text-muted">{app.tagline}</span>
      <span className="mt-4 flex items-center gap-3 border-t border-line px-4 py-3 text-xs text-muted">
        <span className="flex items-center gap-2 whitespace-nowrap">
          <span className="relative z-10 flex">
            <NamedServiceMarks
              services={services}
              label={t("What {name} runs", { name: app.name })}
              onMouseClick={(e) => link.current?.dispatchEvent(new MouseEvent("click", e.nativeEvent))}
            />
          </span>
          {servicesText(services.length)}
        </span>
        <span className="whitespace-nowrap">{t("{size} memory", { size: written(size(app.recommendedMemory)) })}</span>
        {databases.length > 0 && <span className="min-w-0 truncate">{new Intl.ListFormat(locale(), { type: "unit", style: "short" }).format(databases)}</span>}
      </span>
    </div>
  );
}

function LoadingApps() {
  return (
    <SkeletonGroup label={t("Loading the catalog")} className={gridClass}>
      {[44, 60, 52, 48, 64, 40].map((width) => (
        <div key={width} className={cx(tileClass, "h-[169px] px-4 pt-4")}>
          <SkeletonText size="sm" width={`${width}%`} />
          <SkeletonText size="xs" width="35%" />
          <SkeletonText className="mt-3" width="90%" />
          <SkeletonText width="55%" />
        </div>
      ))}
    </SkeletonGroup>
  );
}

export function CatalogPage() {
  const { organization } = useOrganization();
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  const category = params.get("category") ?? "";
  const [catalog, setCatalog] = useState<Catalog>();
  const [loadError, setLoadError] = useState<ApiError | null>(null);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    let cancelled = false;
    api
      .catalog()
      .then((loaded) => !cancelled && setCatalog(loaded))
      .catch((err) => {
        if (cancelled) return;
        if (err instanceof ApiError && err.status === 401) {
          navigate("/login", { replace: true });
          return;
        }
        setLoadError(toApiError(err));
      });
    return () => {
      cancelled = true;
    };
  }, [attempt, navigate]);

  return (
    <CatalogView
      organizationId={organization.id}
      catalog={catalog}
      loadError={loadError}
      onRetry={() => {
        setLoadError(null);
        setAttempt((n) => n + 1);
      }}
      category={category}
      query={params.get("q") ?? ""}
      onQuery={(query) => setParams(catalogSearch(category, query), { replace: true })}
      onClear={() => setParams({}, { replace: true })}
    />
  );
}
