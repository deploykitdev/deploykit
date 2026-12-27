import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { Link as RouterLink, useNavigate, useParams } from "react-router";
import { api, ApiError, formErrors, toApiError, type App, type AppInstall, type Role, type Server, type ServerMetrics, type Template, type TemplateDomain, type TemplateQuestion } from "../../api";
import { Alert } from "../../components/Alert";
import { AppLogo } from "../../components/AppLogo";
import { BackLink } from "../../components/BackLink";
import { Button, buttonClass } from "../../components/Button";
import { Card, CardFooter, CardHeader } from "../../components/Card";
import { cx } from "../../components/cx";
import { Disclosure } from "../../components/Disclosure";
import { EmptyState } from "../../components/EmptyState";
import { Field } from "../../components/Field";
import { CatalogIcon, ServerIcon } from "../../components/icons";
import { Input } from "../../components/Input";
import { OptionTable, OptionTableSkeleton, type OptionTableColumn, type OptionTableItem, type OptionTableRow } from "../../components/OptionTable";
import { PageHeader } from "../../components/PageHeader";
import { PasswordInput } from "../../components/PasswordInput";
import { Select } from "../../components/Select";
import { SkeletonGroup, SkeletonText } from "../../components/Skeleton";
import { StatusLabel } from "../../components/StatusLabel";
import { t } from "../../lang";
import { AddressFields, PortField, type FieldInput } from "../apps/AddressFields";
import { domainPortKey, hostKey, portKey, splitHost, type FormValues } from "../apps/addresses";
import { FirstSteps } from "../apps/FirstSteps";
import { useOrganization } from "../organization/OrganizationLayout";
import { canChangeServers } from "../organization/roles";
import { enrolled } from "../servers/agent";
import { size, written } from "../servers/usage";
import {
  answerKey,
  checkInstall,
  defaultServer,
  fillIn,
  installKeys,
  installNote,
  questionsOf,
  serverRooms,
  toInstall,
  type Question,
  type ServerRoom,
} from "./installForm";
import { Services } from "./parts";
import { asked, lastingStandings, servicesText } from "./template";

const pollMs = 3000;

const columnsClass = "mt-6 grid grid-cols-[minmax(0,1fr)] items-start gap-6 lg:grid-cols-[minmax(0,1fr)_400px]";

export type InstallViewProps = {
  organizationId: string;
  role: Role;
  app?: Template;
  servers?: Server[];
  apps?: App[];
  readings?: Record<string, ServerMetrics | undefined>;
  loadError?: ApiError | null;
  onRetry?: () => void;
  onInstall?: (install: AppInstall) => void;
  installing?: boolean;
  error?: ApiError | null;
  initial?: FormValues;
  checked?: boolean;
};

export function InstallView({ organizationId, role, app, servers, apps = [], readings = {}, loadError, onRetry, onInstall, installing = false, error, initial, checked }: InstallViewProps) {
  const catalog = `/${organizationId}/catalog`;
  if (loadError?.status === 404) {
    return (
      <>
        <PageHeader title={t("App not found")} back={<BackLink to={catalog}>{t("Catalog")}</BackLink>} />
        <Card className="mt-6">
          <EmptyState
            icon={CatalogIcon}
            title={t("The catalog has no such app")}
            actions={
              <RouterLink to={catalog} className={buttonClass()}>
                {t("Go to the catalog")}
              </RouterLink>
            }
          >
            {t("It may have been removed, or the link is wrong.")}
          </EmptyState>
        </Card>
      </>
    );
  }
  if (loadError) {
    return (
      <>
        <PageHeader title={t("Install")} back={<BackLink to={catalog}>{t("Catalog")}</BackLink>} />
        <Alert
          status="error"
          className="mt-6"
          title={t("Couldn't load the app or your servers")}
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
  if (!app) return <LoadingInstall back={<BackLink to={catalog}>{t("Catalog")}</BackLink>} />;
  const appPath = `${catalog}/${app.slug}`;
  return (
    <>
      <PageHeader
        back={<BackLink to={appPath}>{app.name}</BackLink>}
        documentTitle={[t("Install {name}", { name: app.name }), t("Catalog")]}
        title={
          <span className="flex items-center gap-3">
            <AppLogo name={app.name} src={app.logoUrl} srcDark={app.logoDarkUrl} size="lg" />
            <span className="truncate">{t("Install {name}", { name: app.name })}</span>
          </span>
        }
        facts={[t("Version {version}", { version: app.version }), servicesText(lastingStandings(app).length)]}
      />
      <InstallForm
        key={app.slug}
        organizationId={organizationId}
        role={role}
        app={app}
        appPath={appPath}
        servers={servers}
        apps={apps}
        readings={readings}
        onInstall={onInstall}
        installing={installing}
        error={error}
        initial={initial}
        checked={checked}
      />
    </>
  );
}

const sectionClass = "grid grid-cols-[minmax(0,1fr)] gap-4 border-t border-line px-4 py-5 sm:grid-cols-2 sm:px-5";

function InstallForm({
  organizationId,
  role,
  app,
  appPath,
  servers,
  apps,
  readings,
  onInstall,
  installing,
  error,
  initial = {},
  checked = false,
}: {
  organizationId: string;
  role: Role;
  app: Template;
  appPath: string;
  servers?: Server[];
  apps: App[];
  readings: Record<string, ServerMetrics | undefined>;
  onInstall?: (install: AppInstall) => void;
  installing: boolean;
  error?: ApiError | null;
  initial?: FormValues;
  checked?: boolean;
}) {
  const form = useRef<HTMLFormElement>(null);
  const [typed, setTyped] = useState(initial);
  const [checkedKeys, setCheckedKeys] = useState(checked ? installKeys(app) : []);
  const [refusals, setRefusals] = useState(0);
  const [sent, setSent] = useState<FormValues>();
  const rooms = servers && serverRooms(servers, readings);
  const server = servers?.find((s) => s.id === typed.serverId) ?? (rooms && defaultServer(rooms));
  const values = fillIn(app, server, apps, typed);
  const found = checkInstall(app, values);
  const refused = formErrors(error, installKeys(app));
  const { groups, secrets } = asked(app);

  useEffect(() => {
    if (error) goToFirst(form.current, '[role="alert"], [aria-invalid="true"], [data-invalid]');
  }, [error]);

  useEffect(() => {
    if (refusals) goToFirst(form.current, 'p[role="alert"], [aria-invalid="true"]');
  }, [refusals]);

  function errorOf(key: string): string | undefined {
    const changedSince = sent && (sent[key] !== values[key] || sent.serverId !== values.serverId);
    return (checkedKeys.includes(key) ? found[key] : undefined) ?? (changedSince ? undefined : refused.fields[key]);
  }

  function change(changed: FormValues) {
    setTyped({ ...typed, serverId: values.serverId, ...changed });
    setCheckedKeys(checkedKeys.filter((key) => !(key in changed)));
  }

  function check(key: string) {
    setCheckedKeys([...checkedKeys, key]);
  }

  function leaveHost(d: TemplateDomain) {
    const split = splitHost(d, typed);
    if (hostKey(d) in split) change(split);
    else check(hostKey(d));
  }

  function submit(e: FormEvent) {
    e.preventDefault();
    if (installing) return;
    const split = Object.assign({}, ...(app.domains ?? []).map((d) => splitHost(d, typed)));
    const final = fillIn(app, server, apps, { ...typed, ...split });
    change(split);
    setCheckedKeys(installKeys(app));
    if (Object.keys(checkInstall(app, final)).length > 0) {
      setRefusals((n) => n + 1);
      return;
    }
    setSent(final);
    onInstall?.(toInstall(app, final));
  }

  const input = (key: string) => ({
    value: values[key],
    onChange: (value: string) => change({ [key]: value }),
    onBlur: () => check(key),
    error: errorOf(key),
  });
  const answerField = (v: Question) => <AnswerField key={v.name} question={v.ask} {...input(answerKey(v))} />;
  const ungrouped = questionsOf(app).filter((v) => !v.ask.group);
  const name = input("name");
  const canAddServer = canChangeServers(role);

  return (
    <form ref={form} onSubmit={submit} noValidate className={columnsClass}>
      <div className="flex min-w-0 flex-col gap-6">
        {refused.alert && (
          <Alert status="error" title={t("Couldn't install {name}", { name: app.name })}>
            {refused.alert.message}
          </Alert>
        )}
        <Card>
          <CardHeader title={t("Server")}>{t("{name} recommends {size} of memory", { name: app.name, size: written(size(app.recommendedMemory)) })}</CardHeader>
          {!rooms ? (
            <OptionTableSkeleton label={t("Loading your servers")} header={t("Most free memory first")} columns={serverColumns(app)} rows={2} />
          ) : rooms.length === 0 ? (
            <EmptyState
              icon={ServerIcon}
              title={t("No servers yet")}
              actions={
                canAddServer && (
                  <RouterLink to={`/${organizationId}/servers/new`} className={buttonClass({ variant: "primary" })}>
                    {t("Add a server")}
                  </RouterLink>
                )
              }
            >
              {canAddServer
                ? t("Apps run on your own servers. Add one, then come back to install {name}.", { name: app.name })
                : t("Owners and admins add the organization's servers.")}
            </EmptyState>
          ) : (
            <OptionTable
              label={t("Server")}
              header={t("Most free memory first")}
              columns={serverColumns(app)}
              items={serverItems(rooms, app)}
              value={values.serverId || null}
              onValueChange={(serverId) => change({ serverId })}
            />
          )}
          {rooms && rooms.length > 0 && errorOf("serverId") && (
            <p role="alert" className="border-t border-line px-4 py-3 text-xs text-error sm:px-5">
              {errorOf("serverId")}
            </p>
          )}
        </Card>
        {!rooms && <LoadingCard widths={[70, 90, 60]} />}
        {rooms && rooms.length > 0 && (
          <Card>
            <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-4 px-4 py-5 sm:grid-cols-[minmax(0,1fr)_minmax(0,2fr)] sm:px-5">
              <Field label={t("Name")} hint={t("How it appears in your apps.")} error={name.error}>
                <Input value={name.value} onChange={(e) => name.onChange(e.target.value)} onBlur={name.onBlur} autoComplete="off" spellCheck={false} />
              </Field>
              {app.domains && (
                <div className="flex flex-col gap-4">
                  {app.domains.map((d) => (
                    <AddressFields
                      key={d.name}
                      label={app.domains!.length === 1 ? t("Address") : (d.about ?? d.name)}
                      host={{ ...input(hostKey(d)), onBlur: () => leaveHost(d) }}
                      port={input(domainPortKey(d))}
                    />
                  ))}
                  <p className="text-xs text-muted">{t("Plain HTTP: what people send to the app isn't encrypted.")}</p>
                </div>
              )}
            </div>
            {app.ports && (
              <div className={sectionClass}>
                {app.ports.map((p) => (
                  <PortField key={p.name} port={p} {...input(portKey(p))} />
                ))}
              </div>
            )}
            {ungrouped.length > 0 && <div className={sectionClass}>{ungrouped.map(answerField)}</div>}
            {groups.map(({ title, count, optional }) => {
              const asks = questionsOf(app).filter((v) => v.ask.group === title);
              return (
                <SettingsGroup key={title} label={<GroupLabel title={title} n={count} optional={optional} />} wrong={asks.some((v) => errorOf(answerKey(v)))}>
                  {asks.map(answerField)}
                </SettingsGroup>
              );
            })}
            <CardFooter note={secrets > 0 ? t("{n, plural, one {# secret is} other {# secrets are}} generated for you.", { n: secrets }) : undefined}>
              <RouterLink to={appPath} className={buttonClass({ variant: "ghost" })}>
                {t("Cancel")}
              </RouterLink>
              <Button type="submit" variant="primary" busy={installing} busyLabel={t("Installing")}>
                {t("Install {name}", { name: app.name })}
              </Button>
            </CardFooter>
          </Card>
        )}
      </div>
      <div className="flex min-w-0 flex-col gap-6">
        <Services app={app} />
        <FirstSteps steps={app.next ?? []} />
      </div>
    </form>
  );
}

function goToFirst(form: HTMLFormElement | null, selector: string) {
  const problem = form?.querySelector<HTMLElement>(selector);
  problem?.scrollIntoView({ block: "center" });
  problem?.focus({ preventScroll: true });
}

function SettingsGroup({ label, wrong, children }: { label: ReactNode; wrong: boolean; children: ReactNode }) {
  const [open, setOpen] = useState(wrong);
  if (wrong && !open) setOpen(true);
  return (
    <div className="border-t border-line px-4 py-3 sm:px-5">
      <Disclosure label={label} open={open} onOpenChange={setOpen}>
        <div className="grid grid-cols-[minmax(0,1fr)] gap-4 pb-2 sm:grid-cols-2">{children}</div>
      </Disclosure>
    </div>
  );
}

function GroupLabel({ title, n, optional }: { title: string; n: number; optional: boolean }) {
  return (
    <span className="flex items-baseline gap-3">
      {title}
      <span className="font-normal text-muted">
        {optional ? t("{n, plural, one {# optional setting} other {# optional settings}}", { n }) : t("{n, plural, one {# setting} other {# settings}}", { n })}
      </span>
    </span>
  );
}

function AnswerField({ question: q, value, error, onChange, onBlur }: { question: TemplateQuestion } & FieldInput) {
  let control: ReactNode;
  if (q.options) {
    const canStayEmpty = q.optional && !q.default;
    control = (
      <Select
        options={canStayEmpty ? [{ value: "", label: t("answer|Not set") }, ...q.options] : q.options}
        value={canStayEmpty ? value : value || null}
        onValueChange={(v) => onChange(v ?? "")}
        placeholder={canStayEmpty ? t("answer|Not set") : t("answer|Choose one")}
      />
    );
  } else if (q.type === "password") {
    control = <PasswordInput value={value} onChange={(e) => onChange(e.target.value)} onBlur={onBlur} autoComplete="new-password" />;
  } else {
    control = (
      <Input
        type={q.type === "email" ? "email" : "text"}
        inputMode={q.type === "number" ? "decimal" : undefined}
        placeholder={q.default}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onBlur={onBlur}
        autoComplete={q.type === "email" ? "email" : "off"}
        spellCheck={false}
      />
    );
  }
  const hint = [q.hint, q.once && t("You can't change it in deploykit after the install.")].filter(Boolean).join(" ");
  return (
    <Field label={q.label} hint={hint || undefined} optional={q.optional} error={error}>
      {control}
    </Field>
  );
}

function serverColumns(app: Template): OptionTableColumn[] {
  return [
    { header: t("Free memory"), width: "120px", align: "right", hideOnNarrow: true },
    { header: t("With {name}", { name: app.name }), width: "112px" },
  ];
}

function serverItems(rooms: ServerRoom[], app: Template): OptionTableItem[] {
  const now = new Date();
  const ready = rooms.filter((r) => enrolled(r.server));
  const waiting = rooms.filter((r) => !enrolled(r.server));
  return [
    ...ready.map((r) => serverRow(r, app, now)),
    ...(waiting.length ? [{ band: "not-ready", title: t("Not ready"), text: t("A server runs apps once its agent has connected.") }, ...waiting.map((r) => serverRow(r, app, now))] : []),
  ];
}

function serverRow({ server, free, total }: ServerRoom, app: Template, now: Date): OptionTableRow {
  const note = installNote(server, now);
  const left = free === undefined ? undefined : free - app.recommendedMemory;
  return {
    value: server.id,
    label: server.name,
    mono: true,
    disabled: !enrolled(server),
    facts: [server.size && <span className={cx("font-mono", note && "max-sm:hidden")}>{server.size}</span>, note && <StatusLabel kind={note.kind}>{note.label}</StatusLabel>],
    cells: [
      free === undefined || total === undefined ? <span className="text-muted">—</span> : t("{free} of {total}", { free: written(size(free)), total: written(size(total)) }),
      left === undefined ? (
        <span className="text-muted">—</span>
      ) : left >= 0 ? (
        <StatusLabel kind="healthy">{t("{size} left", { size: written(size(left)) })}</StatusLabel>
      ) : (
        <StatusLabel kind="warning">{t("{size} short", { size: written(size(-left)) })}</StatusLabel>
      ),
    ],
  };
}

function LoadingInstall({ back }: { back: ReactNode }) {
  return (
    <>
      <PageHeader title={<SkeletonText size="metric" width={220} />} documentTitle={t("Catalog")} back={back} facts={[<SkeletonText size="sm" width={180} />]} />
      <SkeletonGroup label={t("Loading the app")} className={columnsClass}>
        <LoadingCard widths={[70, 90, 60]} />
        <LoadingCard widths={[60, 72, 50, 64]} />
      </SkeletonGroup>
    </>
  );
}

function LoadingCard({ widths }: { widths: number[] }) {
  return (
    <Card className="flex flex-col gap-3 p-5">
      {widths.map((width) => (
        <SkeletonText key={width} width={`${width}%`} />
      ))}
    </Card>
  );
}

export function InstallPage() {
  const { template = "" } = useParams();
  const { organization } = useOrganization();
  const navigate = useNavigate();
  const [app, setApp] = useState<Template>();
  const [servers, setServers] = useState<Server[]>();
  const [apps, setApps] = useState<App[]>();
  const [readings, setReadings] = useState<Record<string, ServerMetrics | undefined>>({});
  const [loadError, setLoadError] = useState<ApiError | null>(null);
  const [attempt, setAttempt] = useState(0);
  const [installing, setInstalling] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);

  useEffect(() => {
    let cancelled = false;
    const failed = (err: unknown) => {
      if (cancelled) return;
      if (err instanceof ApiError && err.status === 401) {
        navigate("/login", { replace: true });
        return;
      }
      setLoadError(toApiError(err));
    };
    api
      .template(template)
      .then((loaded) => !cancelled && setApp(loaded))
      .catch(failed);
    Promise.all([api.servers(organization.id), api.apps(organization.id)])
      .then(([{ servers: loaded }, { apps: installed }]) => {
        if (cancelled) return;
        setServers(loaded);
        setApps(installed);
      })
      .catch(failed);
    return () => {
      cancelled = true;
    };
  }, [template, organization.id, attempt, navigate]);

  useEffect(() => {
    if (!servers) return;
    let cancelled = false;
    for (const s of servers.filter((s) => enrolled(s) && s.connected)) {
      api
        .liveServerMetrics(organization.id, s.id)
        .then(({ metrics }) => !cancelled && setReadings((all) => ({ ...all, [s.id]: metrics.at(-1) })))
        .catch(() => {});
    }
    const waitingForAgent = servers.length > 0 && !servers.some(enrolled);
    const timer = waitingForAgent
      ? setTimeout(() => {
          api
            .servers(organization.id)
            .then((list) => !cancelled && setServers(list.servers))
            .catch((err) => {
              if (cancelled) return;
              if (err instanceof ApiError && err.status === 401) {
                navigate("/login", { replace: true });
                return;
              }
              setServers([...servers]);
            });
        }, pollMs)
      : undefined;
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [servers, organization.id, navigate]);

  async function install(values: AppInstall) {
    if (installing) return;
    setInstalling(true);
    setError(null);
    try {
      const made = await api.installApp(organization.id, values);
      navigate(`/${organization.id}/apps/${made.id}`);
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        navigate("/login", { replace: true });
        return;
      }
      setError(toApiError(err));
      setInstalling(false);
    }
  }

  return (
    <InstallView
      organizationId={organization.id}
      role={organization.role}
      app={app?.slug === template ? app : undefined}
      servers={servers}
      apps={apps}
      readings={readings}
      loadError={loadError}
      onRetry={() => {
        setLoadError(null);
        setAttempt((n) => n + 1);
      }}
      onInstall={install}
      installing={installing}
      error={error}
    />
  );
}
