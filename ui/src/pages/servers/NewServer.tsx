import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { Link as RouterLink, useNavigate } from "react-router";
import {
  api,
  ApiError,
  formErrors,
  toApiError,
  type AgentRelease,
  type Connection,
  type NewBroughtServer,
  type Provider,
  type Region,
  type Role,
  type Server,
  type ServerOptions,
  type Size,
} from "../../api";
import { Alert } from "../../components/Alert";
import { AppLogo } from "../../components/AppLogo";
import { BackLink } from "../../components/BackLink";
import { Button, buttonClass } from "../../components/Button";
import { Card, CardBody, CardFooter, CardHeader } from "../../components/Card";
import { ChangeNotice } from "../../components/ChangeNotice";
import { Checkbox } from "../../components/Checkbox";
import { ChoiceCard, ChoiceCardGroup } from "../../components/ChoiceCard";
import { Disclosure } from "../../components/Disclosure";
import { EmptyState } from "../../components/EmptyState";
import { Field } from "../../components/Field";
import { InfoIcon, SearchIcon, ServerIcon } from "../../components/icons";
import { Input } from "../../components/Input";
import { KeyValueList } from "../../components/KeyValueList";
import { Link, LinkButton } from "../../components/Link";
import { mono, MonoText } from "../../components/MonoText";
import { OptionTable, OptionTableSkeleton, type OptionTableColumn, type OptionTableItem, type OptionTableRow } from "../../components/OptionTable";
import { PageHeader } from "../../components/PageHeader";
import { SkeletonText } from "../../components/Skeleton";
import { Metric } from "../../components/Stat";
import { Time } from "../../components/Time";
import { useToast } from "../../components/Toast";
import { t } from "../../lang";
import { FormAlert } from "../account/AccountPage";
import { useOrganization } from "../organization/OrganizationLayout";
import { canChangeServers } from "../organization/roles";
import { providerTitle, serverMakers } from "../settings/providers";
import { settingsPath } from "../settings/sections";
import { defaultSSHPort, listenPort } from "./agent";
import { checkAddress, checkPort, checkServerName, defaultServerName } from "./checks";
import { rememberInstall } from "./installs";
import {
  archName,
  cheapestIn,
  countryName,
  inStock,
  madeIn,
  memory,
  monthlyPrice,
  priceChange,
  recommendedSize,
  regionName,
  regionsWithSizes,
  sizeGroups,
  sizeIn,
} from "./sizes";

export type NewServerValues = { connectionId: string; region: string; size: string; name: string; securityUpdates: boolean };

export type ServerKind = "provider" | "own";

export type BringValues = { name?: string; address?: string; advanced?: boolean; ssh?: boolean; sshPort?: string; listen?: boolean };

export type NewServerViewProps = {
  organizationId: string;
  role: Role;
  /** Left out while they load. */
  connections?: Connection[];
  providers?: Provider[];
  /** The organization's servers, whose names a new one can't take and whose accounts and locations come first. */
  servers?: Server[];
  loadError?: ApiError | null;
  onRetry?: () => void;
  connectionId?: string;
  onConnectionChange?: (id: string) => void;
  /** The chosen connection's options; left out while they load. */
  options?: ServerOptions;
  optionsError?: ApiError | null;
  onRetryOptions?: () => void;
  pending?: boolean;
  error?: ApiError | null;
  onCreate?: (values: NewServerValues) => void;
  kind?: ServerKind;
  onKindChange?: (kind: ServerKind) => void;
  release?: AgentRelease;
  onBring?: (values: NewBroughtServer) => void;
  bringValues?: BringValues;
};

export function NewServerView({
  organizationId,
  role,
  connections,
  providers,
  servers,
  loadError,
  onRetry,
  connectionId,
  onConnectionChange,
  options,
  optionsError,
  onRetryOptions,
  pending = false,
  error,
  onCreate,
  kind: wantedKind = "provider",
  onKindChange,
  release,
  onBring,
  bringValues,
}: NewServerViewProps) {
  const list = `/${organizationId}/servers`;
  const makers = serverMakers(connections, providers);
  const loaded = connections && providers && servers;
  const allowed = loaded && canChangeServers(role);
  const connection = makers.find((c) => c.id === connectionId) ?? makers[0];
  const kind = connection ? wantedKind : "own";
  const kindCard = <KindCard organizationId={organizationId} kind={kind} canMake={Boolean(connection)} onKindChange={onKindChange} />;
  return (
    <>
      <PageHeader
        back={<BackLink to={list}>{t("Servers")}</BackLink>}
        title={t("New server")}
        documentTitle={[t("New server"), t("Servers")]}
      />
      {allowed && kind === "own" ? (
        <BringServerForm list={list} servers={servers} kindCard={kindCard} pending={pending} error={error} onBring={onBring} initial={bringValues} />
      ) : allowed && connection ? (
        <NewServerForm
          kindCard={kindCard}
          release={release}
          organizationId={organizationId}
          list={list}
          makers={makers}
          providers={providers}
          servers={servers}
          connection={connection}
          onConnectionChange={onConnectionChange}
          options={options}
          optionsError={optionsError}
          onRetryOptions={onRetryOptions}
          pending={pending}
          error={error}
          onCreate={onCreate}
        />
      ) : (
        <div className="mt-6 flex max-w-2xl flex-col gap-6">
          {loadError ? (
            <Alert
              status="error"
              title={t("Couldn't load the connections")}
              action={
                <Button size="sm" onClick={onRetry}>
                  {t("Try again")}
                </Button>
              }
            >
              {loadError.message}
            </Alert>
          ) : !loaded ? null : (
            <Card>
              <EmptyState icon={ServerIcon} title={t("Only owners and admins add servers")}>
                {t("A provider bills the organization for each server it makes.")}
              </EmptyState>
            </Card>
          )}
        </div>
      )}
    </>
  );
}

type Choice = { connectionId: string; region?: string; size?: { id: string; region: string } };

function NewServerForm({
  kindCard,
  release,
  organizationId,
  list,
  makers,
  providers,
  servers,
  connection,
  onConnectionChange,
  options,
  optionsError,
  onRetryOptions,
  pending,
  error,
  onCreate,
}: {
  organizationId: string;
  list: string;
  makers: Connection[];
  providers: Provider[];
  servers: Server[];
  connection: Connection;
  onConnectionChange?: (id: string) => void;
  options?: ServerOptions;
  optionsError?: ApiError | null;
  onRetryOptions?: () => void;
  pending: boolean;
  error?: ApiError | null;
  onCreate?: (values: NewServerValues) => void;
  kindCard: ReactNode;
  release?: AgentRelease;
}) {
  const [stored, setChoice] = useState<Choice>({ connectionId: connection.id });
  // null until typed in, while it follows the location.
  const [typedName, setTypedName] = useState<string | null>(null);
  const [nameError, setNameError] = useState<string>();
  const [securityUpdates, setSecurityUpdates] = useState(true);
  const choice: Choice = stored.connectionId === connection.id ? stored : { connectionId: connection.id };
  const provider = providerTitle(providers, connection.provider);
  const taken = new Set(servers.map((s) => s.name));
  const siblings = new Set(makers.filter((c) => c.provider === connection.provider).map((c) => c.id));
  const serversIn = (region: string) => servers.filter((s) => s.region === region && !!s.connectionId && siblings.has(s.connectionId)).length;

  const choose = (next: Omit<Choice, "connectionId">) => setChoice({ ...choice, ...next, connectionId: connection.id });

  const all = options ? regionsWithSizes(options) : [];
  const stocked = all.filter((r) => options!.sizes.some((s) => inStock(s, r.id)));
  const regions = [...stocked, ...all.filter((r) => !stocked.includes(r))];
  const region = stocked.find((r) => r.id === choice.region) ?? defaultRegion(stocked, serversIn);
  const recommended = options && region ? recommendedSize(options, region.id) : undefined;
  const wanted = choice.size && options?.sizes.find((s) => s.id === choice.size!.id);
  const wantedIn = wanted ? regions.find((r) => r.id === choice.size!.region) : undefined;
  const { size, moved } = options && region ? sizeIn(options, region.id, wanted) : {};
  const change = moved && wantedIn && size ? priceChange(options!, moved, wantedIn.id, size, region!.id) : undefined;
  const name = typedName ?? (region ? defaultServerName(region.id, taken) : "");
  const shown = formErrors(error, ["name"]);

  function submit(e: FormEvent) {
    e.preventDefault();
    if (pending || !options) return;
    const wrong = checkServerName(name).name;
    setNameError(wrong);
    if (wrong || !region || !size) return;
    onCreate?.({ connectionId: connection.id, region: region.id, size: size.id, name, securityUpdates });
  }

  return (
    <form onSubmit={submit} noValidate className="mt-6 grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_400px]">
      <div className="flex min-w-0 flex-col gap-6">
        {kindCard}
        <AccountCard
          organizationId={organizationId}
          makers={makers}
          providers={providers}
          servers={servers}
          value={connection.id}
          onValueChange={(id) => id !== connection.id && onConnectionChange?.(id)}
        />
        {optionsError ? (
          <Alert
            status="error"
            title={t("Couldn't load the locations and sizes")}
            action={
              <Button size="sm" onClick={onRetryOptions}>
                {t("Try again")}
              </Button>
            }
          >
            {optionsError.message}
          </Alert>
        ) : options && stocked.length === 0 ? (
          <Alert status="warning" title={t("No sizes available")}>
            {t("{provider} can't make a server anywhere right now. Try again later.", { provider })}
          </Alert>
        ) : (
          <>
            <Card>
              <CardHeader title={t("Location")}>{t("A server can't move later")}</CardHeader>
              {options && region ? (
                <OptionTable
                  label={t("Location")}
                  header={t("City")}
                  columns={regionColumns(options)}
                  items={regions.map((r) => regionRow(options, r, wanted, serversIn(r.id), !stocked.includes(r)))}
                  value={region.id}
                  onValueChange={(id) => choose({ region: id })}
                />
              ) : (
                <OptionTableSkeleton label={t("Loading the locations")} header={t("City")} columns={regionColumns(options)} rows={4} />
              )}
            </Card>
            <Card>
              <CardHeader title={region ? t("Sizes in {region}", { region: region.name }) : t("Sizes")}>{options?.currency && t("{provider}'s prices", { provider })}</CardHeader>
              {moved && size && region && (
                <ChangeNotice action={wantedIn && <LinkButton onClick={() => choose({ region: wantedIn.id })}>{t("Back to {region}", { region: wantedIn.name })}</LinkButton>}>
                  <MonoText>
                    {madeIn(moved, region.id)
                      ? t("{from} is out of stock in {region} right now, so {to} is chosen instead.", { from: mono(moved.id), region: region.name, to: mono(size.id) })
                      : t("{from} isn't made in {region}, so {to} is chosen instead.", { from: mono(moved.id), region: region.name, to: mono(size.id) })}
                  </MonoText>
                </ChangeNotice>
              )}
              {options && region ? (
                <OptionTable
                  label={t("Size")}
                  columns={sizeColumns(options)}
                  items={sizeItems(options, region, recommended, provider)}
                  value={size?.id ?? null}
                  onValueChange={(id) => choose({ size: { id, region: region.id } })}
                />
              ) : (
                <OptionTableSkeleton label={t("Loading the sizes")} header={t("Size")} columns={sizeColumns(options)} rows={5} />
              )}
            </Card>
          </>
        )}
      </div>
      <Card className="lg:sticky lg:top-8">
        {shown.alert && (
          <div className="px-5 pt-4">
            <FormAlert error={shown.alert} />
          </div>
        )}
        <div className="px-5 py-4">
          <Field label={t("Name")} hint={t("Also its hostname.")} error={nameError ?? shown.fields.name}>
            <Input
              mono
              value={name}
              onChange={(e) => setTypedName(e.target.value)}
              onBlur={() => typedName !== null && setNameError(checkServerName(name).name)}
              autoComplete="off"
              spellCheck={false}
            />
          </Field>
          <SecurityUpdatesCheckbox checked={securityUpdates} onCheckedChange={setSecurityUpdates} />
        </div>
        <div className="border-t border-line px-5 py-3">
          <KeyValueList items={summary(connection, provider, region, size)} />
        </div>
        <div className="border-t border-line px-5 py-4">
          {options?.currency || !options ? (
            <>
              <p>
                <Metric
                  value={options && size && region ? monthlyPrice(options, size, region.id) : <SkeletonText size="metric" width={72} className="inline-flex align-top" />}
                  unit={t("a month")}
                />
              </p>
              <p className="mt-1 text-ui text-muted">{t("Billed by {provider}, before tax; deploykit charges nothing.", { provider })}</p>
            </>
          ) : (
            <p className="text-ui text-muted">{t("{provider} charges nothing for it.", { provider })}</p>
          )}
          {release && !release.url && (
            <Note>{t("Servers have no address to reach deploykit at, so deploykit will connect to this one over SSH.")}</Note>
          )}
          {change && moved && wantedIn && (
            <p className="mt-3 flex items-start gap-1.5 text-ui text-fg">
              <InfoIcon aria-hidden className="mt-0.5 size-4 shrink-0 text-muted" />
              <span>
                <MonoText>
                  {change.more
                    ? t("{amount} more than {size} in {region}.", { amount: change.amount, size: mono(moved.id), region: wantedIn.name })
                    : t("{amount} less than {size} in {region}.", { amount: change.amount, size: mono(moved.id), region: wantedIn.name })}
                </MonoText>
              </span>
            </p>
          )}
        </div>
        <CardFooter>
          <RouterLink to={list} className={buttonClass({ variant: "ghost" })}>
            {t("Cancel")}
          </RouterLink>
          <Button type="submit" variant="primary" busy={pending} busyLabel={t("Creating server")}>
            {t("Create server")}
          </Button>
        </CardFooter>
      </Card>
    </form>
  );
}

function Note({ children }: { children: ReactNode }) {
  return (
    <p className="mt-3 flex items-start gap-1.5 text-ui text-fg">
      <InfoIcon aria-hidden className="mt-0.5 size-4 shrink-0 text-muted" />
      <span>{children}</span>
    </p>
  );
}

function KindCard({ organizationId, kind, canMake, onKindChange }: { organizationId: string; kind: ServerKind; canMake: boolean; onKindChange?: (kind: ServerKind) => void }) {
  return (
    <Card>
      <CardHeader title={t("Where it runs")}>
        {!canMake && (
          <Link to={settingsPath(organizationId, "connections")} variant="card">
            {t("Connect a provider")}
          </Link>
        )}
      </CardHeader>
      <CardBody>
        <ChoiceCardGroup label={t("Where it runs")} hideLabel value={kind} onValueChange={(k) => onKindChange?.(k as ServerKind)}>
          <ChoiceCard
            value="provider"
            title={t("At a provider")}
            description={canMake ? t("deploykit creates it through your account and installs its agent.") : t("Connect an account at a provider first.")}
            disabled={!canMake}
          />
          <ChoiceCard value="own" title={t("Your own server")} description={t("Any Linux machine you can run one command on as root.")} />
        </ChoiceCardGroup>
      </CardBody>
    </Card>
  );
}

const bringKeys = ["name", "address", "sshPort", "listenPort"] as const;

function SecurityUpdatesCheckbox({ checked, onCheckedChange }: { checked: boolean; onCheckedChange: (checked: boolean) => void }) {
  return (
    <Checkbox
      label={t("Automatic security updates")}
      hint={t("The server installs them on its own, every day. You can change this later.")}
      checked={checked}
      onCheckedChange={onCheckedChange}
      className="mt-4"
    />
  );
}

function BringServerForm({
  list,
  servers,
  kindCard,
  pending,
  error,
  onBring,
  initial = {},
}: {
  list: string;
  servers: Server[];
  kindCard: ReactNode;
  pending: boolean;
  error?: ApiError | null;
  onBring?: (values: NewBroughtServer) => void;
  initial?: BringValues;
}) {
  const taken = new Set(servers.map((s) => s.name));
  const [typedName, setTypedName] = useState<string | null>(initial.name ?? null);
  const [address, setAddress] = useState(initial.address ?? "");
  const [ssh, setSSH] = useState(initial.ssh ?? true);
  const [sshPort, setSSHPort] = useState(initial.sshPort ?? String(defaultSSHPort));
  const [listen, setListen] = useState(initial.listen ?? false);
  const [advanced, setAdvanced] = useState(initial.advanced ?? false);
  const [securityUpdates, setSecurityUpdates] = useState(true);
  const [errors, setErrors] = useState<{ name?: string; address?: string; sshPort?: string }>({});
  const name = typedName ?? defaultServerName("server", taken);
  const shown = formErrors(error, bringKeys);
  const trimmed = address.trim();
  const reachable = trimmed !== "";
  const sshPortError = errors.sshPort ?? shown.fields.sshPort;
  const advancedError = sshPortError ?? shown.fields.listenPort;

  function submit(e: FormEvent) {
    e.preventDefault();
    if (pending) return;
    const next = {
      name: checkServerName(name).name,
      address: checkAddress(trimmed),
      sshPort: reachable && ssh ? checkPort(sshPort.trim()) : undefined,
    };
    setErrors(next);
    if (next.sshPort) setAdvanced(true);
    if (next.name || next.address || next.sshPort) return;
    onBring?.({
      name,
      securityUpdates,
      ...(reachable && {
        address: trimmed,
        sshPort: ssh ? Number(sshPort.trim()) : 0,
        ...(listen && { listenPort }),
      }),
    });
  }

  const needsAddress = t("Needs an address.");
  return (
    <form onSubmit={submit} noValidate className="mt-6 grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_400px]">
      <div className="flex min-w-0 flex-col gap-6">
        {kindCard}
        <Card>
          <CardHeader title={t("How deploykit reaches it")} />
          <CardBody className="flex flex-col gap-4">
            <Field
              label={t("Public IP address")}
              optional
              hint={t("Lets deploykit connect to the server too, for when it can't reach deploykit.")}
              error={errors.address ?? shown.fields.address}
            >
              <Input
                mono
                name="address"
                value={address}
                onChange={(e) => setAddress(e.target.value)}
                onBlur={() => setErrors((x) => ({ ...x, address: checkAddress(address.trim()) }))}
                placeholder="203.0.113.10"
                autoComplete="off"
                spellCheck={false}
                className="sm:w-80"
              />
            </Field>
            <Disclosure label={t("Advanced")} open={advanced || Boolean(advancedError)} onOpenChange={setAdvanced}>
              <Checkbox
                label={t("Connect over SSH")}
                hint={reachable ? t("deploykit reaches the agent through the server's SSH daemon.") : needsAddress}
                checked={ssh}
                onCheckedChange={setSSH}
                disabled={!reachable}
              />
              <Field label={t("SSH port")} error={sshPortError}>
                <Input
                  mono
                  name="sshPort"
                  inputMode="numeric"
                  value={sshPort}
                  onChange={(e) => setSSHPort(e.target.value)}
                  onBlur={() => reachable && ssh && setErrors((x) => ({ ...x, sshPort: checkPort(sshPort.trim()) }))}
                  disabled={!reachable || !ssh}
                  autoComplete="off"
                  className="w-28"
                />
              </Field>
              <Checkbox
                label={t("Let deploykit dial the agent")}
                hint={reachable ? t("The agent listens on port {port}. Open it to deploykit in the server's firewall.", { port: listenPort }) : needsAddress}
                checked={reachable && listen}
                onCheckedChange={setListen}
                disabled={!reachable}
              />
              {shown.fields.listenPort && <p className="text-xs text-error">{shown.fields.listenPort}</p>}
            </Disclosure>
          </CardBody>
        </Card>
      </div>
      <Card className="lg:sticky lg:top-8">
        {shown.alert && (
          <div className="px-5 pt-4">
            <FormAlert error={shown.alert} />
          </div>
        )}
        <div className="px-5 py-4">
          <Field label={t("Name")} hint={t("How deploykit names it; the machine keeps its own hostname.")} error={errors.name ?? shown.fields.name}>
            <Input
              mono
              name="name"
              value={name}
              onChange={(e) => setTypedName(e.target.value)}
              onBlur={() => typedName !== null && setErrors((x) => ({ ...x, name: checkServerName(name).name }))}
              autoComplete="off"
              spellCheck={false}
            />
          </Field>
          <SecurityUpdatesCheckbox checked={securityUpdates} onCheckedChange={setSecurityUpdates} />
        </div>
        <div className="border-t border-line px-5 py-3">
          <KeyValueList
            items={[
              { label: t("Address"), value: reachable ? trimmed : <span className="text-subtle">—</span>, mono: reachable },
              { label: t("SSH"), value: reachable && ssh ? t("Port {port}", { port: sshPort.trim() || "—" }) : t("Off") },
              { label: t("Agent port"), value: reachable && listen ? String(listenPort) : t("Off") },
            ]}
          />
        </div>
        <div className="border-t border-line px-5 py-4">
          <p className="text-ui text-muted">{t("deploykit charges nothing for it. Next, you run one command on it to install the agent.")}</p>
        </div>
        <CardFooter>
          <RouterLink to={list} className={buttonClass({ variant: "ghost" })}>
            {t("Cancel")}
          </RouterLink>
          <Button type="submit" variant="primary" busy={pending} busyLabel={t("Adding server")}>
            {t("Add server")}
          </Button>
        </CardFooter>
      </Card>
    </form>
  );
}

function defaultRegion(stocked: Region[], serversIn: (region: string) => number): Region | undefined {
  const busiest = [...stocked].sort((a, b) => serversIn(b.id) - serversIn(a.id))[0];
  return busiest && serversIn(busiest.id) > 0 ? busiest : stocked[0];
}

function summary(connection: Connection, provider: string, region: Region | undefined, size: Size | undefined) {
  const dash = <span className="text-subtle">—</span>;
  return [
    {
      label: t("Account"),
      value: (
        <span className="inline-flex items-center gap-2">
          <AppLogo name={provider} size="xs" />
          {connection.name === provider ? provider : t("{account}, {provider}", { account: connection.name, provider })}
        </span>
      ),
    },
    { label: t("Location"), value: region ? regionName(region) : dash },
    { label: t("Size"), value: size ? size.id : dash, mono: !!size },
    { label: t("Architecture"), value: size ? archName(size.arch) : dash },
    { label: t("CPUs"), value: size ? size.cpus : dash },
    { label: t("Memory"), value: size ? memory(size) : dash },
    { label: t("Disk"), value: size ? t("{n} GB", { n: size.diskGb }) : dash },
  ];
}

function regionColumns(options: ServerOptions | undefined): OptionTableColumn[] {
  return [...(options && !options.currency ? [] : [{ header: t("From"), align: "right" as const, width: "72px" }]), { header: t("ID"), align: "right", width: "56px", hideOnNarrow: true }];
}

function regionRow(options: ServerOptions, region: Region, wanted: Size | undefined, servers: number, disabled: boolean): OptionTableRow {
  const from = cheapestIn(options, region.id);
  return {
    value: region.id,
    label: region.name,
    disabled,
    facts: [
      countryName(region),
      servers > 0 && t("{n, plural, one {# of your servers} other {# of your servers}}", { n: servers }),
      disabled ? (
        t("Nothing in stock")
      ) : wanted && !madeIn(wanted, region.id) ? (
        <MonoText>{t("No {size}", { size: mono(wanted.id) })}</MonoText>
      ) : wanted && !inStock(wanted, region.id) ? (
        <MonoText>{t("{size} out of stock", { size: mono(wanted.id) })}</MonoText>
      ) : null,
    ],
    cells: [...(options.currency ? [<span className="text-muted">{from ?? "—"}</span>] : []), <span className="font-mono text-xs text-muted">{region.id}</span>],
  };
}

function sizeColumns(options: ServerOptions | undefined): OptionTableColumn[] {
  return [
    { header: t("CPUs"), align: "right", width: "48px" },
    { header: t("Memory"), align: "right", width: "72px" },
    { header: t("Disk"), align: "right", width: "72px", hideOnNarrow: true },
    ...(options && !options.currency ? [] : [{ header: t("A month"), align: "right" as const, width: "80px" }]),
  ];
}

function sizeRow(options: ServerOptions, size: Size, region: string, recommended: Size | undefined, disabled = false): OptionTableRow {
  const price = monthlyPrice(options, size, region);
  return {
    value: size.id,
    label: size.id,
    mono: true,
    disabled,
    facts: [size.id === recommended?.id && t("Recommended to start"), disabled && archName(size.arch)],
    cells: [
      size.cpus,
      memory(size),
      t("{n} GB", { n: size.diskGb }),
      ...(options.currency ? [<span className="font-medium text-fg group-data-disabled:font-normal group-data-disabled:text-subtle">{price ?? "—"}</span>] : []),
    ],
  };
}

function archText(arch: string) {
  if (arch === "amd64") return t("Intel and AMD. Runs any app's image.");
  if (arch === "arm64") return t("Some apps' images only run on x86.");
  return undefined;
}

function sizeItems(options: ServerOptions, region: Region, recommended: Size | undefined, provider: string): OptionTableItem[] {
  const groups = sizeGroups(options, region.id);
  return [
    ...groups.arches.flatMap(({ arch, sizes }) => [{ band: arch, title: archName(arch), text: archText(arch) }, ...sizes.map((s) => sizeRow(options, s, region.id, recommended))]),
    ...(groups.soldOut.length
      ? [
          { band: "sold-out", title: t("Out of stock"), text: t("{provider} has none in {region} right now.", { provider, region: region.name }) },
          ...groups.soldOut.map((s) => sizeRow(options, s, region.id, undefined, true)),
        ]
      : []),
    ...(groups.notMade.length ? [{ band: "not-made", title: t("Not made here"), text: <span className="font-mono">{groups.notMade.map((s) => s.id).join(" ")}</span> }] : []),
  ];
}

const manyAccounts = 5;

function AccountCard({
  organizationId,
  makers,
  providers,
  servers,
  value,
  onValueChange,
}: {
  organizationId: string;
  makers: Connection[];
  providers: Provider[];
  servers: Server[];
  value: string;
  onValueChange: (id: string) => void;
}) {
  const connect = (
    <Link to={settingsPath(organizationId, "connections")} variant="card">
      {t("Connect another")}
    </Link>
  );
  const count = (id: string) => servers.filter((s) => s.connectionId === id).length;
  const describe = (c: Connection) => {
    const provider = providerTitle(providers, c.provider);
    const n = count(c.id);
    return n === 0 ? t("{provider}, no servers yet", { provider }) : t("{provider}, {n, plural, one {# server} other {# servers}}", { provider, n });
  };
  if (makers.length === 1) {
    const [only] = makers;
    return (
      <Card>
        <CardHeader title={t("Account")}>{connect}</CardHeader>
        <div className="flex items-center gap-3 px-4 py-3 sm:px-5">
          <AppLogo name={providerTitle(providers, only.provider)} />
          <div className="min-w-0 flex-1">
            <p className="truncate text-ui font-medium">{only.name}</p>
            <p className="truncate text-ui text-muted">{describe(only)}</p>
          </div>
          <p className="text-ui text-muted max-sm:hidden">{t("Your only account")}</p>
        </div>
      </Card>
    );
  }
  if (makers.length >= manyAccounts) {
    return (
      <Card>
        <CardHeader title={t("Account")}>{connect}</CardHeader>
        <AccountTable makers={makers} providers={providers} servers={servers} value={value} onValueChange={onValueChange} />
      </Card>
    );
  }
  return (
    <Card>
      <CardHeader title={t("Account")}>{connect}</CardHeader>
      <CardBody>
        <ChoiceCardGroup label={t("Account")} hideLabel value={value} onValueChange={onValueChange}>
          {makers.map((c) => (
            <ChoiceCard key={c.id} value={c.id} media={<AppLogo name={providerTitle(providers, c.provider)} />} title={c.name} description={describe(c)} />
          ))}
        </ChoiceCardGroup>
      </CardBody>
    </Card>
  );
}

const recentAccounts = 5;

function AccountTable({ makers, providers, servers, value, onValueChange }: { makers: Connection[]; providers: Provider[]; servers: Server[]; value: string; onValueChange: (id: string) => void }) {
  const [query, setQuery] = useState("");
  const [all, setAll] = useState(false);
  const stats = new Map(makers.map((c) => [c.id, { n: 0, newest: undefined as string | undefined }]));
  for (const s of servers) {
    const st = s.connectionId ? stats.get(s.connectionId) : undefined;
    if (!st) continue;
    st.n++;
    if (!st.newest || s.createdAt > st.newest) st.newest = s.createdAt;
  }
  const oneProvider = new Set(makers.map((c) => c.provider)).size === 1;
  const sorted = [...makers].sort((a, b) => (stats.get(b.id)!.newest ?? "").localeCompare(stats.get(a.id)!.newest ?? "") || b.createdAt.localeCompare(a.createdAt));
  const q = query.trim().toLowerCase();
  const matches = q ? sorted.filter((c) => c.name.toLowerCase().includes(q) || providerTitle(providers, c.provider).toLowerCase().includes(q)) : sorted;
  let shown = matches;
  if (!q && !all && matches.length > recentAccounts) {
    shown = matches.slice(0, recentAccounts);
    const chosen = matches.find((c) => c.id === value);
    if (chosen && !shown.includes(chosen)) shown = [chosen, ...shown.slice(0, recentAccounts - 1)];
  }
  const rows: OptionTableItem[] = shown.map((c) => {
    const st = stats.get(c.id)!;
    return {
      value: c.id,
      media: <AppLogo name={providerTitle(providers, c.provider)} size="xs" />,
      label: c.name,
      facts: [!oneProvider && providerTitle(providers, c.provider)],
      cells: [<span className="text-fg">{st.n}</span>, st.newest ? <Time date={new Date(st.newest)} className="text-muted" /> : <span className="text-subtle">—</span>],
    };
  });
  if (q && matches.length === 0) {
    rows.push({ band: "none", text: t("No account matches."), action: <LinkButton onClick={() => setQuery("")}>{t("Clear search")}</LinkButton> });
  } else if (shown.length < matches.length) {
    rows.push({
      band: "more",
      text: t("{n, plural, one {# more} other {# more}}", { n: matches.length - shown.length }),
      action: <LinkButton onClick={() => setAll(true)}>{t("Show all {n}", { n: matches.length })}</LinkButton>,
    });
  }
  return (
    <>
      <div className="px-4 py-3 sm:px-5">
        <Input
          icon={SearchIcon}
          aria-label={t("Search accounts")}
          placeholder={t("{n, plural, one {Search # account} other {Search # accounts}}", { n: makers.length })}
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          className="sm:w-[280px]"
        />
      </div>
      <OptionTable
        label={t("Account")}
        header={t("Newest server first")}
        columns={[
          { header: t("Servers"), align: "right", width: "56px" },
          { header: t("Newest server"), align: "right", width: "112px", hideOnNarrow: true },
        ]}
        items={rows}
        value={value}
        onValueChange={onValueChange}
        className="border-t border-line"
      />
    </>
  );
}

export function NewServer() {
  const { organization } = useOrganization();
  const navigate = useNavigate();
  const toast = useToast();
  const [connections, setConnections] = useState<Connection[]>();
  const [providers, setProviders] = useState<Provider[]>();
  const [servers, setServers] = useState<Server[]>();
  const [loadError, setLoadError] = useState<ApiError | null>(null);
  const [attempt, setAttempt] = useState(0);
  const [connectionId, setConnectionId] = useState<string>();
  const [options, setOptions] = useState<{ connectionId: string; options?: ServerOptions; error?: ApiError }>();
  const [optionsAttempt, setOptionsAttempt] = useState(0);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);
  const [kind, setKind] = useState<ServerKind>("provider");
  const [release, setRelease] = useState<AgentRelease>();

  useEffect(() => {
    let cancelled = false;
    api
      .agentRelease()
      .then((r) => !cancelled && setRelease(r))
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    let cancelled = false;
    Promise.all([api.connections(organization.id), api.providers(), api.servers(organization.id)])
      .then(([conns, catalog, list]) => {
        if (cancelled) return;
        setConnections(conns.connections);
        setProviders(catalog.providers);
        setServers(list.servers);
      })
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
  }, [organization.id, attempt, navigate]);

  const makers = serverMakers(connections, providers);
  const chosen = connectionId ?? defaultConnection(makers, servers);
  const allowed = canChangeServers(organization.role);

  useEffect(() => {
    if (!chosen || !allowed) return;
    let cancelled = false;
    api
      .serverOptions(organization.id, chosen)
      .then((o) => !cancelled && setOptions({ connectionId: chosen, options: o }))
      .catch((err) => {
        if (cancelled) return;
        if (err instanceof ApiError && err.status === 401) {
          navigate("/login", { replace: true });
          return;
        }
        setOptions({ connectionId: chosen, error: toApiError(err) });
      });
    return () => {
      cancelled = true;
    };
  }, [organization.id, chosen, allowed, optionsAttempt, navigate]);

  const current = options?.connectionId === chosen ? options : undefined;

  async function create(values: NewServerValues) {
    if (pending) return;
    setPending(true);
    setError(null);
    try {
      const made = await api.createServer(organization.id, values);
      toast.add({ title: t("Creating {name}", { name: made.name }) });
      navigate(`/${organization.id}/servers`);
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        navigate("/login", { replace: true });
        return;
      }
      setError(toApiError(err));
    } finally {
      setPending(false);
    }
  }

  async function bring(values: NewBroughtServer) {
    if (pending) return;
    setPending(true);
    setError(null);
    try {
      const { install, ...made } = await api.bringServer(organization.id, values);
      rememberInstall(made.id, install);
      navigate(`/${organization.id}/servers/${made.id}`);
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        navigate("/login", { replace: true });
        return;
      }
      setError(toApiError(err));
    } finally {
      setPending(false);
    }
  }

  return (
    <NewServerView
      kind={kind}
      onKindChange={(k) => {
        setError(null);
        setKind(k);
      }}
      release={release}
      onBring={bring}
      organizationId={organization.id}
      role={organization.role}
      connections={connections}
      providers={providers}
      servers={servers}
      loadError={loadError}
      onRetry={() => {
        setLoadError(null);
        setAttempt((n) => n + 1);
      }}
      connectionId={chosen}
      onConnectionChange={(id) => {
        setError(null);
        setConnectionId(id);
      }}
      options={current?.options}
      optionsError={current?.error}
      onRetryOptions={() => {
        setOptions(undefined);
        setOptionsAttempt((n) => n + 1);
      }}
      pending={pending}
      error={error}
      onCreate={create}
    />
  );
}

function defaultConnection(makers: Connection[], servers: Server[] | undefined): string | undefined {
  if (!servers) return undefined;
  const newest = [...servers].filter((s) => makers.some((c) => c.id === s.connectionId)).sort((a, b) => b.createdAt.localeCompare(a.createdAt))[0];
  return newest?.connectionId ?? makers[0]?.id;
}
