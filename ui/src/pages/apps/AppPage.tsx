import { useState, type ReactNode } from "react";
import { Link as RouterLink, useNavigate, useParams } from "react-router";
import { api, ApiError, toApiError, type App, type AppSettings, type AppStep, type ContainerState, type Deployment, type Role, type Server, type Template } from "../../api";
import { Alert } from "../../components/Alert";
import { AppLogo } from "../../components/AppLogo";
import { BackLink } from "../../components/BackLink";
import { Button, buttonClass, IconButton } from "../../components/Button";
import { Card, CardFooter, CardHeader } from "../../components/Card";
import { CodeBlock } from "../../components/CodeBlock";
import { CopyButton } from "../../components/CopyField";
import { cx } from "../../components/cx";
import { EmptyState } from "../../components/EmptyState";
import { AppIcon, ExternalIcon, MoreIcon } from "../../components/icons";
import { KeyValueList } from "../../components/KeyValueList";
import { Link } from "../../components/Link";
import { Menu, MenuItem, MenuPopup, MenuSeparator, MenuTrigger } from "../../components/Menu";
import { PageHeader } from "../../components/PageHeader";
import { StepIcon } from "../../components/Pipeline";
import { SkeletonGroup, SkeletonText } from "../../components/Skeleton";
import { StatusLabel } from "../../components/StatusLabel";
import { Time } from "../../components/Time";
import { useToast } from "../../components/Toast";
import { formatDuration } from "../../format";
import { t } from "../../lang";
import { useOrganization } from "../organization/OrganizationLayout";
import { canRemoveApps } from "../organization/roles";
import { changeablePorts, servedAddresses, servesItsAddress, type Addresses } from "./addresses";
import { AppDialogs, type AppAction } from "./AppDialogs";
import { ChangeAddressDialog } from "./ChangeAddressDialog";
import { FirstSteps } from "./FirstSteps";
import { plainText } from "./logs";
import { LogsCard } from "./LogsCard";
import { awayText, failedContainerStatus, isComingUp, progressSteps, progressTitle, trouble } from "./progress";
import { allReady, appStatus, containerStatus, domainAddress, domainUrl, isServing, isSettled, reportsCurrent, wentBack } from "./status";
import { useApp, useAppSettings, useFirstSteps, useTemplate } from "./useApp";
import { useAppLogs, type AppLogsState } from "./useAppLogs";

type Failure = { title: string; error: ApiError };

export type AppViewProps = {
  organizationId: string;
  role: Role;
  app?: App;
  server?: Server;
  deployments?: Deployment[];
  template?: Template | "gone";
  steps?: AppStep[];
  settings?: AppSettings;
  logs?: AppLogsState;
  notFound?: boolean;
  loadError?: ApiError | null;
  onRetry?: () => void;
  now?: Date;
  failure?: Failure | null;
  confirming?: AppAction | null;
  confirmingKey?: number;
  busy?: boolean;
  onAsk?: (action: AppAction) => void;
  onCancel?: () => void;
  onStart?: () => void;
  onStop?: () => void;
  onRemove?: (deleteData: boolean) => void;
  onForget?: () => void;
  onTryAgain?: () => void;
  addressError?: ApiError | null;
  onChangeAddress?: (addresses: Addresses) => void;
};

export function AppView({
  organizationId,
  role,
  app,
  server,
  deployments = [],
  template,
  steps = [],
  settings,
  logs = {},
  notFound,
  loadError,
  onRetry,
  now = new Date(),
  failure,
  confirming,
  confirmingKey,
  busy = false,
  onAsk,
  onCancel,
  onStart,
  onStop,
  onRemove,
  onForget,
  onTryAgain,
  addressError,
  onChangeAddress,
}: AppViewProps) {
  const list = `/${organizationId}/apps`;
  const back = <BackLink to={list}>{t("Apps")}</BackLink>;
  if (notFound) return <NotFound list={list} back={back} />;
  if (loadError) {
    return (
      <>
        <PageHeader back={back} title={t("App")} documentTitle={t("Apps")} />
        <Alert
          status="error"
          className="mt-6 max-w-2xl"
          title={t("Couldn't load the app")}
          action={
            <Button size="sm" onClick={onRetry}>
              {t("Try again")}
            </Button>
          }
        >
          {loadError.message}
        </Alert>
      </>
    );
  }
  if (!app || !server) return <Loading back={back} />;

  const admin = canRemoveApps(role);
  const status = appStatus(app, server);
  const serving = isServing(app);
  const disconnected = !server.connected;
  const removing = app.want === "removed";
  const stopped = app.want === "stopped" && isSettled(app);
  const serverName = server.name;
  const [deployment] = deployments;
  const served = servedAddresses(app, deployments);
  const domain = served.domains.at(0);
  const catalogEntry = template === "gone" ? undefined : template;
  const problem = trouble(app);
  const canChangeAddress = settings && app.domains.length + changeablePorts(app, settings).length > 0;
  const waysOn = problem?.canTryAgain && (
    <span className="flex gap-2">
      {problem.portTaken && canChangeAddress && (
        <Button size="sm" onClick={() => onAsk?.("address")}>
          {t("Change address")}
        </Button>
      )}
      <Button size="sm" onClick={onTryAgain} busy={busy && !confirming} busyLabel={t("Trying again")}>
        {t("Try again")}
      </Button>
    </span>
  );
  const forget = removing && admin && (
    <Button size="sm" onClick={() => onAsk?.("forget")}>
      {t("Forget app")}
    </Button>
  );
  const waitsForServer = disconnected && !reportsCurrent(app);
  return (
    <>
      <PageHeader
        back={back}
        documentTitle={[app.name, t("Apps")]}
        title={
          <span className="flex items-center gap-3">
            <AppLogo name={catalogEntry?.name ?? app.template} template={app.template} src={catalogEntry?.logoUrl} srcDark={catalogEntry?.logoDarkUrl} size="lg" />
            <span className="truncate">{app.name}</span>
          </span>
        }
        status={<StatusLabel kind={status.kind}>{status.label}</StatusLabel>}
        facts={[
          domain && <span className="font-mono break-all">{domainAddress(domain)}</span>,
          <ServerLink organizationId={organizationId} server={server} />,
          deployment && !wentBack(app) && t("Version {version}", { version: deployment.version }),
        ]}
        actions={
          !removing && (
            <>
              {serving && domain && (
                <a href={domainUrl(domain)} target="_blank" rel="noreferrer" className={buttonClass({ variant: "primary" })}>
                  {t("Open {name}", { name: app.name })}
                  <ExternalIcon aria-hidden />
                </a>
              )}
              <Menu>
                <MenuTrigger render={<IconButton icon={MoreIcon} label={t("Actions for {name}", { name: app.name })} variant="secondary" />} />
                <MenuPopup align="end">
                  {app.want === "stopped" ? <MenuItem onClick={onStart}>{t("Start app")}</MenuItem> : <MenuItem onClick={() => onAsk?.("stop")}>{t("Stop app")}</MenuItem>}
                  {canChangeAddress && <MenuItem onClick={() => onAsk?.("address")}>{t("Change address")}</MenuItem>}
                  {admin && (
                    <>
                      <MenuSeparator />
                      <MenuItem destructive onClick={() => onAsk?.("remove")}>
                        {t("Remove app")}
                      </MenuItem>
                    </>
                  )}
                </MenuPopup>
              </Menu>
            </>
          )
        }
      />
      <div className="mt-6 flex flex-col gap-6">
        {failure && (
          <Alert status="error" title={failure.title}>
            {failure.error.message}
          </Alert>
        )}
        {disconnected && (
          <Alert status="warning" title={t("{server} is disconnected", { server: serverName })} action={forget}>
            {awayText(app)}
          </Alert>
        )}
        {removing && !disconnected && (
          <Alert status="info" title={t("Removing {name}", { name: app.name })}>
            {app.deleteVolumes ? t("It is being deleted from {server}, with its data.", { server: serverName }) : t("It is being deleted from {server}. Its data stays there.", { server: serverName })}
          </Alert>
        )}
        {app.sendProblem && !disconnected && (
          <Alert status="warning" title={t("{server} can't be told what to run", { server: serverName })} action={forget}>
            {app.sendProblem.message}
          </Alert>
        )}
        {problem && (
          <Alert status={problem.status} title={problem.title} action={!problem.output && (waysOn || (!disconnected && !app.sendProblem && forget))}>
            {problem.text}
            {problem.output && (
              <div className="mt-2 flex flex-col items-start gap-3">
                <CodeBlock value={plainText(problem.output)} copyLabel={t("Copy output")} maxLines={6} className="w-full" />
                {waysOn || (!disconnected && !app.sendProblem && forget)}
              </div>
            )}
          </Alert>
        )}
        {stopped && (
          <Alert
            status="info"
            title={t("{name} is stopped", { name: app.name })}
            action={
              <Button size="sm" onClick={onStart} busy={busy} busyLabel={t("Starting")}>
                {t("Start app")}
              </Button>
            }
          >
            {t("Nobody can reach it until you start it again. Its data is kept.")}
          </Alert>
        )}
        <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-6 lg:grid-cols-[minmax(0,1fr)_400px]">
          <div className="flex min-w-0 flex-col gap-6 max-lg:contents">
            {isComingUp(app) && (!disconnected || waitsForServer) && <Progress app={app} deployment={deployment} waiting={waitsForServer} now={now} />}
            <Services app={app} now={now} />
            <LogsCard
              logs={logs}
              containers={[...(app.state?.containers ?? []), ...(app.state?.wentBackTo ?? [])].map((c) => c.name)}
              connected={!disconnected}
              live={!stopped}
            />
          </div>
          <div className="flex min-w-0 flex-col gap-6 max-lg:contents">
            {app.want === "running" && <FirstSteps steps={steps} serving={serving} canOpen={servesItsAddress(app)} />}
            <Details organizationId={organizationId} app={app} served={served} server={server} deployment={deployment} template={template} now={now} />
          </div>
        </div>
      </div>
      <AppDialogs key={`ask-${confirmingKey}`} app={app} serverName={serverName} confirming={confirming} busy={busy} onStop={onStop} onRemove={onRemove} onForget={onForget} onCancel={onCancel} />
      {settings && (
        <ChangeAddressDialog
          key={`address-${confirmingKey}`}
          app={app}
          settings={settings}
          open={confirming === "address"}
          busy={busy}
          error={addressError}
          onChange={onChangeAddress}
          onCancel={onCancel}
        />
      )}
    </>
  );
}

function ServerLink({ organizationId, server }: { organizationId: string; server: Server }) {
  return (
    <Link to={`/${organizationId}/servers/${server.id}`} className="font-mono">
      {server.name}
    </Link>
  );
}

function Progress({ app, deployment, waiting, now }: { app: App; deployment?: Deployment; waiting: boolean; now: Date }) {
  const timed = !waiting && deployment?.status === "in_progress";
  return (
    <Card>
      <CardHeader title={progressTitle(app, deployment)}>
        {timed && <span className="tabular-nums">{t("{duration} so far", { duration: formatDuration((now.getTime() - Date.parse(deployment.createdAt)) / 1000) })}</span>}
      </CardHeader>
      <ol className="px-4 py-3 text-ui sm:px-5">
        {progressSteps(app).map((step) => (
          <li key={step.name} className="flex h-8 items-center gap-2">
            <StepIcon state={step.state} />
            <span className={cx("min-w-0 flex-1 truncate", step.state === "running" ? "font-medium" : step.state === "waiting" && "text-muted")}>{step.name}</span>
            {step.note && <span className="shrink-0 text-muted tabular-nums">{step.note}</span>}
          </li>
        ))}
      </ol>
      <CardFooter note={t("You can leave this page. The server carries on without it.")} />
    </Card>
  );
}

function Services({ app, now }: { app: App; now: Date }) {
  if (!app.state) return null;
  const { containers, wentBackTo } = app.state;
  if (containers.length === 0 && !wentBackTo?.length) return null;
  return (
    <Card>
      <CardHeader title={t("Services")} />
      {wentBackTo?.length ? (
        <>
          <Band title={t("Previous deployment")}>{allReady(wentBackTo) ? t("Still running") : t("Coming back")}</Band>
          <ServiceRows containers={wentBackTo} now={now} />
          <Band title={t("New deployment")} className="border-t">
            {t("Couldn't start")}
          </Band>
          <ServiceRows containers={containers} failed now={now} />
        </>
      ) : (
        <ServiceRows containers={containers} failed={app.state.phase === "failed"} now={now} />
      )}
    </Card>
  );
}

function Band({ title, className, children }: { title: string; className?: string; children: ReactNode }) {
  return (
    <div className={cx("flex h-9 items-center gap-3 border-b border-line bg-page px-4 text-xs sm:px-5", className)}>
      <h3 className="font-medium">{title}</h3>
      <span className="text-muted">{children}</span>
    </div>
  );
}

function ServiceRows({ containers, failed = false, now }: { containers: ContainerState[]; failed?: boolean; now: Date }) {
  return (
    <ul>
      {containers.map((c) => {
        const status = failed ? failedContainerStatus(c) : containerStatus(c);
        const up = c.ready && !c.runOnce && c.startedAt;
        return (
          <li key={c.name} className="flex min-h-11 flex-wrap items-center gap-x-3 gap-y-0.5 border-b border-line px-4 py-2 text-ui last:border-b-0 sm:px-5">
            <span className="min-w-0 truncate font-mono font-medium">{c.name}</span>
            <span className="flex min-w-0 flex-1 gap-3 text-xs text-muted">
              {c.runOnce && <span>{t("Runs once on each deploy")}</span>}
              {up && <Time date={new Date(up)} now={now} label={(time) => t("since {time}", { time })} />}
              {c.restarts ? <span className="tabular-nums">{t("{n, plural, one {# restart} other {# restarts}}", { n: c.restarts })}</span> : null}
            </span>
            <StatusLabel kind={status.kind} className="shrink-0">
              {status.label}
            </StatusLabel>
          </li>
        );
      })}
    </ul>
  );
}

function Address({ value, href }: { value: string; href: string }) {
  const toast = useToast();
  return (
    <span className="flex items-center gap-1">
      <Link href={href} target="_blank" rel="noreferrer" className="min-w-0 truncate font-mono">
        {value}
      </Link>
      <CopyButton value={href} label={t("Copy address")} onFail={() => toast.add({ type: "error", title: t("Couldn't copy it"), description: t("Select the address and copy it yourself.") })} />
    </span>
  );
}

function Details({ organizationId, app, served, server, deployment, template, now }: { organizationId: string; app: App; served: Addresses; server: Server; deployment?: Deployment; template?: Template | "gone"; now: Date }) {
  const loading = <SkeletonText width={120} />;
  const host = served.domains.at(0)?.host ?? server.ipv4;
  return (
    <Card>
      <CardHeader title={t("Details")} />
      <KeyValueList
        className="px-4 py-2.5 sm:px-5"
        items={[
          ...served.domains.map((d) => ({
            label: served.domains.length > 1 ? <span className="font-mono">{d.name}</span> : t("Address"),
            value: <Address value={domainAddress(d)} href={domainUrl(d)} />,
          })),
          ...served.ports.map((p) => ({
            label: served.ports.length > 1 ? <span className="font-mono">{p.name}</span> : t("Port"),
            value: (
              <span className="font-mono">
                {host ? domainAddress({ name: p.name, host, hostPort: p.hostPort }) : p.hostPort}
                <span className="text-muted">/{p.protocol}</span>
              </span>
            ),
          })),
          { label: t("Server"), value: <ServerLink organizationId={organizationId} server={server} /> },
          ...(wentBack(app) ? [] : [{ label: t("Version"), value: deployment?.version ?? loading }]),
          {
            label: t("Source"),
            value: !template ? (
              loading
            ) : template === "gone" ? (
              <span className="text-muted">{t("No longer in the catalog")}</span>
            ) : (
              <Link to={`/${organizationId}/catalog/${template.slug}`}>{t("{name} in the catalog", { name: template.name })}</Link>
            ),
          },
          { label: t("Installed"), value: <Time date={new Date(app.createdAt)} now={now} /> },
        ]}
      />
    </Card>
  );
}

function NotFound({ list, back }: { list: string; back: ReactNode }) {
  return (
    <>
      <PageHeader back={back} title={t("App not found")} documentTitle={[t("App not found"), t("Apps")]} />
      <Card className="mt-6 max-w-2xl">
        <EmptyState
          icon={AppIcon}
          title={t("App not found")}
          actions={
            <RouterLink to={list} className={buttonClass()}>
              {t("Back to apps")}
            </RouterLink>
          }
        >
          {t("It was removed, or it belongs to another organization.")}
        </EmptyState>
      </Card>
    </>
  );
}

function Loading({ back }: { back: ReactNode }) {
  return (
    <>
      <PageHeader back={back} title={<SkeletonText size="metric" width={200} />} documentTitle={t("Apps")} facts={[<SkeletonText size="sm" width={260} />]} />
      <SkeletonGroup label={t("Loading the app")} className="mt-6 grid grid-cols-[minmax(0,1fr)] items-start gap-6 lg:grid-cols-[minmax(0,1fr)_400px]">
        {[
          [80, 55, 70],
          [60, 72, 50, 64],
        ].map((widths, i) => (
          <Card key={i} className="flex flex-col gap-3 p-5">
            {widths.map((width) => (
              <SkeletonText key={width} width={`${width}%`} />
            ))}
          </Card>
        ))}
      </SkeletonGroup>
    </>
  );
}

export function AppPage() {
  const { organization, app = "" } = useParams();
  return <LoadedAppPage key={`${organization}/${app}`} id={app} />;
}

function LoadedAppPage({ id }: { id: string }) {
  const { organization } = useOrganization();
  const navigate = useNavigate();
  const toast = useToast();
  const list = `/${organization.id}/apps`;
  const [confirming, setConfirming] = useState<AppAction | null>(null);
  const [confirmingKey, setConfirmingKey] = useState(0);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<Failure | null>(null);
  const [addressError, setAddressError] = useState<ApiError | null>(null);

  const logOut = () => navigate("/login", { replace: true });
  const { loaded, notFound, error, readAgain, changed } = useApp(organization.id, id, {
    onLoggedOut: logOut,
    onRemoved: (app) => {
      toast.add({ title: t("{name} is removed", { name: app.name }) });
      navigate(list, { replace: true });
    },
  });
  const app = loaded?.app;
  const template = useTemplate(app?.template);
  const steps = useFirstSteps(organization.id, app);
  const settings = useAppSettings(organization.id, app);
  const logs = useAppLogs(organization.id, id, {
    connected: loaded?.server?.connected ?? false,
    running: !app || app.want !== "stopped" || !isSettled(app),
  });

  async function run(failed: string, act: () => Promise<void>) {
    if (busy) return;
    const started = confirming;
    setBusy(true);
    setFailure(null);
    try {
      await act();
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        logOut();
        return;
      }
      setFailure({ title: failed, error: toApiError(err) });
      readAgain();
    } finally {
      setConfirming((asking) => (asking === started ? null : asking));
      setBusy(false);
    }
  }

  async function changeAddress(addresses: Addresses) {
    if (busy || !app) return;
    setBusy(true);
    setAddressError(null);
    try {
      const deployment = await api.deployAgain(organization.id, id, app.deploymentId, addresses);
      changed({ ...app, want: "running", deploymentId: deployment.id, domains: deployment.domains, ports: deployment.ports });
      setConfirming(null);
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        logOut();
        return;
      }
      setAddressError(toApiError(err));
      readAgain();
    } finally {
      setBusy(false);
    }
  }

  const name = app?.name ?? "";
  return (
    <AppView
      organizationId={organization.id}
      role={organization.role}
      app={app}
      server={loaded?.server}
      deployments={loaded?.deployments}
      template={template}
      steps={steps}
      settings={settings}
      logs={logs}
      notFound={notFound}
      loadError={error}
      onRetry={readAgain}
      failure={failure}
      confirming={confirming}
      confirmingKey={confirmingKey}
      busy={busy}
      onAsk={(action) => {
        setFailure(null);
        setConfirming(action);
        setConfirmingKey((n) => n + 1);
      }}
      onCancel={() => !busy && setConfirming(null)}
      onStart={() => run(t("Couldn't start {name}", { name }), async () => changed(await api.updateApp(organization.id, id, { want: "running" })))}
      onStop={() => run(t("Couldn't stop {name}", { name }), async () => changed(await api.updateApp(organization.id, id, { want: "stopped" })))}
      onRemove={(deleteData) => run(t("Couldn't remove {name}", { name }), async () => changed(await api.removeApp(organization.id, id, deleteData)))}
      onForget={() =>
        run(t("Couldn't forget {name}", { name }), async () => {
          await api.forgetApp(organization.id, id);
          toast.add({ title: t("deploykit forgot {name}", { name }) });
          navigate(list, { replace: true });
        })
      }
      onTryAgain={() =>
        app &&
        run(t("Couldn't try {name} again", { name }), async () => {
          const deployment = await api.deployAgain(organization.id, id, app.deploymentId);
          changed({ ...app, want: "running", deploymentId: deployment.id });
        })
      }
      addressError={addressError}
      onChangeAddress={changeAddress}
    />
  );
}
