import { Link as RouterLink } from "react-router";
import type { App, Server, TemplateSummary } from "../../api";
import { AppLogo } from "../../components/AppLogo";
import { cx } from "../../components/cx";
import { Cell, DataTable, foldCell, foldTitle, HeaderCell, Row, RowTitle, TableBody, TableHead } from "../../components/DataTable";
import { ExternalIcon } from "../../components/icons";
import { Link } from "../../components/Link";
import { SkeletonGroup, SkeletonText } from "../../components/Skeleton";
import { StatusLabel } from "../../components/StatusLabel";
import { Time } from "../../components/Time";
import { t } from "../../lang";
import { problemReason, problemsFirst } from "./list";
import { servesItsAddress } from "./addresses";
import { appStatus, domainAddress, domainUrl } from "./status";

const appCell = cx(foldTitle, "max-sm:pr-4 sm:w-2/5 sm:max-w-0");

export function AppsTable({
  organizationId,
  apps,
  servers,
  templates,
  now,
  showServer = false,
}: {
  organizationId: string;
  apps: App[];
  servers: Server[];
  templates: TemplateSummary[];
  now: Date;
  showServer?: boolean;
}) {
  const serverOf = (app: App) => servers.find((s) => s.id === app.serverId);
  return (
    <DataTable>
      <AppsHead showServer={showServer} />
      <TableBody>
        {problemsFirst(apps, serverOf).map((app) => (
          <AppRow
            key={app.id}
            organizationId={organizationId}
            app={app}
            server={serverOf(app)}
            template={templates.find((entry) => entry.slug === app.template)}
            now={now}
            showServer={showServer}
          />
        ))}
      </TableBody>
    </DataTable>
  );
}

export function LoadingAppsTable({ showServer = false }: { showServer?: boolean }) {
  return (
    <SkeletonGroup label={t("Loading apps")}>
      <DataTable aria-hidden>
        <AppsHead showServer={showServer} />
        <TableBody>
          {[40, 52, 32].map((width) => (
            <Row key={width}>
              <Cell className={appCell}>
                <SkeletonText size="sm" width={`${width}%`} />
              </Cell>
              {(showServer ? [72, 80, 64] : [72, 64]).map((cellWidth, i) => (
                <Cell key={i} className={foldCell}>
                  <SkeletonText width={cellWidth} />
                </Cell>
              ))}
            </Row>
          ))}
        </TableBody>
      </DataTable>
    </SkeletonGroup>
  );
}

function AppsHead({ showServer }: { showServer: boolean }) {
  return (
    <TableHead className={foldCell}>
      <HeaderCell>{t("App")}</HeaderCell>
      <HeaderCell>{t("Status")}</HeaderCell>
      {showServer && <HeaderCell>{t("Server")}</HeaderCell>}
      <HeaderCell>{t("Installed")}</HeaderCell>
    </TableHead>
  );
}

function AppRow({
  organizationId,
  app,
  server,
  template,
  now,
  showServer,
}: {
  organizationId: string;
  app: App;
  server?: Server;
  template?: TemplateSummary;
  now: Date;
  showServer: boolean;
}) {
  const status = appStatus(app, server);
  const reason = problemReason(app, server);
  const address = app.domains.length > 0 && <Address app={app} />;
  const statusLabel = (size?: "sm") => (
    <StatusLabel kind={status.kind} size={size}>
      {status.label}
    </StatusLabel>
  );
  return (
    <Row>
      <Cell className={appCell}>
        <div className="flex items-center gap-3">
          <AppLogo name={template?.name ?? app.template} template={app.template} src={template?.logoUrl} srcDark={template?.logoDarkUrl} />
          <RowTitle
            title={
              <RouterLink to={`/${organizationId}/apps/${app.id}`} className="focus-ring rounded underline-offset-2 hover:underline">
                {app.name}
              </RouterLink>
            }
            meta={address ? [address] : undefined}
            folded={reason || address ? [statusLabel("sm"), reason ?? address] : [statusLabel("sm")]}
          />
        </div>
      </Cell>
      <Cell className={cx(foldCell, "py-1.5")}>
        {statusLabel()}
        {reason && <p className="mt-0.5 line-clamp-2 max-w-md text-xs text-muted">{reason}</p>}
      </Cell>
      {showServer && (
        <Cell className={foldCell}>
          {server ? (
            <Link to={`/${organizationId}/servers/${server.id}`} className="font-mono font-normal!">
              {server.name}
            </Link>
          ) : (
            <span className="text-muted">—</span>
          )}
        </Cell>
      )}
      <Cell className={cx(foldCell, "whitespace-nowrap text-muted")}>
        <Time date={new Date(app.createdAt)} now={now} />
      </Cell>
    </Row>
  );
}

function Address({ app }: { app: App }) {
  const [domain] = app.domains;
  if (!servesItsAddress(app)) return <span className="font-mono">{domainAddress(domain)}</span>;
  return (
    <Link href={domainUrl(domain)} target="_blank" rel="noreferrer" className="inline-flex max-w-full items-center gap-1 align-top font-mono font-normal! text-muted! hover:text-fg!">
      <span className="truncate">{domainAddress(domain)}</span>
      <ExternalIcon aria-hidden className="size-3.5 shrink-0" />
      <span className="sr-only">{t("(opens in a new tab)")}</span>
    </Link>
  );
}
