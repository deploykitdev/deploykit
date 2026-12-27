import { Link as RouterLink } from "react-router";
import type { ApiError, App, Server, TemplateSummary } from "../../api";
import { Alert } from "../../components/Alert";
import { Button, buttonClass } from "../../components/Button";
import { Card, CardHeader } from "../../components/Card";
import { EmptyState } from "../../components/EmptyState";
import { AppIcon } from "../../components/icons";
import { t } from "../../lang";
import { AppsTable, LoadingAppsTable } from "../apps/AppsTable";

export type ServerApps = { apps?: App[]; templates?: TemplateSummary[]; error?: ApiError | null; onRetry?: () => void };

export function AppsCard({ server: s, state: { apps, templates, error, onRetry }, now }: { server: Server; state: ServerApps; now: Date }) {
  if (error) {
    return (
      <Alert
        status="error"
        title={t("Couldn't load the apps")}
        action={
          <Button size="sm" onClick={onRetry}>
            {t("Try again")}
          </Button>
        }
      >
        {error.message}
      </Alert>
    );
  }
  return (
    <Card>
      <CardHeader title={t("Apps")}>{apps && apps.length > 0 && t("{n, plural, one {# app} other {# apps}}", { n: apps.length })}</CardHeader>
      {!apps || !templates ? (
        <LoadingAppsTable />
      ) : apps.length === 0 ? (
        <EmptyState
          icon={AppIcon}
          title={t("No apps on this server")}
          actions={
            <RouterLink to={`/${s.organizationId}/catalog`} className={buttonClass()}>
              {t("Browse catalog")}
            </RouterLink>
          }
        >
          {t("Pick one from the catalog and choose this server when you install it.")}
        </EmptyState>
      ) : (
        <AppsTable organizationId={s.organizationId} apps={apps} servers={[s]} templates={templates} now={now} />
      )}
    </Card>
  );
}
