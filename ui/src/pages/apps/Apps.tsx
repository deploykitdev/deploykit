import { Link as RouterLink, useSearchParams } from "react-router";
import { api, type ApiError, type App, type Server, type TemplateSummary } from "../../api";
import { Alert } from "../../components/Alert";
import { Button, buttonClass } from "../../components/Button";
import { Card, CardFooter } from "../../components/Card";
import { EmptyState } from "../../components/EmptyState";
import { FilterBar } from "../../components/FilterBar";
import { AppIcon, SearchIcon } from "../../components/icons";
import { Input } from "../../components/Input";
import { PageHeader } from "../../components/PageHeader";
import { SkeletonText } from "../../components/Skeleton";
import { t } from "../../lang";
import { useOrganization } from "../organization/OrganizationLayout";
import { AppsTable, LoadingAppsTable } from "./AppsTable";
import { hasProblem, matchesApp, nextPoll } from "./list";
import { usePolled } from "./usePolled";
import { useTemplates } from "./useTemplates";

const searchFrom = 6;

export type AppsViewProps = {
  organizationId: string;
  apps?: App[];
  servers?: Server[];
  templates?: TemplateSummary[];
  loadError?: ApiError | null;
  onRetry?: () => void;
  query?: string;
  onQuery?: (query: string) => void;
  now?: Date;
};

export function AppsView({ organizationId, apps, servers = [], templates, loadError, onRetry, query = "", onQuery, now = new Date() }: AppsViewProps) {
  const catalog = `/${organizationId}/catalog`;
  const problems = apps?.filter((app) => hasProblem(app, servers.find((s) => s.id === app.serverId))).length ?? 0;
  const shown = apps?.filter((app) => matchesApp(app, query.trim())) ?? [];
  let facts;
  if (apps && apps.length > 0) {
    facts = [
      t("{n, plural, one {# app} other {# apps}}", { n: apps.length }),
      problems > 0 && <span className="text-fg">{t("{n, plural, one {# needs attention} other {# need attention}}", { n: problems })}</span>,
    ];
  } else if (!apps && !loadError) {
    facts = [<SkeletonText size="sm" width={72} />];
  }
  return (
    <>
      <PageHeader
        title={t("Apps")}
        facts={facts}
        actions={
          apps &&
          apps.length > 0 && (
            <RouterLink to={catalog} className={buttonClass({ variant: "primary" })}>
              {t("Browse catalog")}
            </RouterLink>
          )
        }
      />
      <div className="mt-6">
        {loadError ? (
          <Alert
            status="error"
            title={t("Couldn't load the apps")}
            action={
              <Button size="sm" onClick={onRetry}>
                {t("Try again")}
              </Button>
            }
          >
            {loadError.message}
          </Alert>
        ) : !apps || !templates ? (
          <Card>
            <LoadingAppsTable showServer />
          </Card>
        ) : apps.length === 0 ? (
          <Card>
            <EmptyState
              icon={AppIcon}
              title={t("No apps yet")}
              actions={
                <RouterLink to={catalog} className={buttonClass({ variant: "primary", size: "lg" })}>
                  {t("Browse catalog")}
                </RouterLink>
              }
            >
              {t("Pick an app from the catalog and one of your servers. deploykit installs it there and keeps it running.")}
            </EmptyState>
          </Card>
        ) : (
          <>
            {(apps.length >= searchFrom || query) && (
              <FilterBar
                search={<Input type="search" icon={SearchIcon} aria-label={t("Find an app or address")} placeholder={t("Find an app or address")} value={query} onChange={(e) => onQuery?.(e.target.value)} />}
              />
            )}
            <Card>
              {shown.length === 0 ? (
                <EmptyState icon={SearchIcon} title={t("No app matches")} actions={<Button onClick={() => onQuery?.("")}>{t("Clear search")}</Button>}>
                  {t("Search looks at the apps' names and addresses.")}
                </EmptyState>
              ) : (
                <>
                  <AppsTable organizationId={organizationId} apps={shown} servers={servers} templates={templates} now={now} showServer />
                  <CardFooter
                    className="justify-start"
                    note={
                      shown.length < apps.length
                        ? t("Showing {shown} of {n, plural, one {# app} other {# apps}}", { shown: shown.length, n: apps.length })
                        : t("Showing {n, plural, one {# app} other {all # apps}}", { n: apps.length })
                    }
                  />
                </>
              )}
            </Card>
          </>
        )}
      </div>
    </>
  );
}

export function Apps() {
  const { organization } = useOrganization();
  const [params, setParams] = useSearchParams();
  const templates = useTemplates();
  const { value, error, retry } = usePolled(
    organization.id,
    async () => {
      const [{ apps }, { servers }] = await Promise.all([api.apps(organization.id), api.servers(organization.id)]);
      return { apps, servers };
    },
    ({ apps }) => nextPoll(apps),
  );
  return (
    <AppsView
      organizationId={organization.id}
      apps={value?.apps}
      servers={value?.servers}
      templates={templates}
      loadError={error}
      onRetry={retry}
      query={params.get("q") ?? ""}
      onQuery={(query) => setParams(query ? { q: query } : {}, { replace: true })}
    />
  );
}
