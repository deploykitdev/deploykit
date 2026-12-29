import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router";
import { api, ApiError, formErrors, toApiError, type Connection, type Credentials, type Provider, type Role } from "../../api";
import { Alert } from "../../components/Alert";
import { Button, IconButton } from "../../components/Button";
import { Card } from "../../components/Card";
import { Dialog } from "../../components/Dialog";
import { EmptyState } from "../../components/EmptyState";
import { Field } from "../../components/Field";
import { CloudIcon, MoreIcon } from "../../components/icons";
import { Input } from "../../components/Input";
import { Menu, MenuItem, MenuPopup, MenuSeparator, MenuTrigger } from "../../components/Menu";
import { PasswordInput } from "../../components/PasswordInput";
import { SkeletonText } from "../../components/Skeleton";
import { Time } from "../../components/Time";
import { useToast } from "../../components/Toast";
import { t } from "../../lang";
import { FormAlert } from "../account/AccountPage";
import { useOrganization } from "../organization/OrganizationLayout";
import { canChangeConnections } from "../organization/roles";
import { checkConnectionName, checkCredentials, type ConnectionErrors } from "./checks";
import { ConnectCard, connectionCount, ConnectionRow, ConnectionTable, ConnectionTableSkeleton } from "./ConnectionTable";
import { fieldCopy, providerCopy, providerTitle } from "./providers";
import { SettingsPage } from "./SettingsPage";

type Failure = { title: string; error: ApiError };

export type Editing =
  | { kind: "connect"; provider: Provider }
  | { kind: "rename"; connection: Connection }
  | { kind: "replace"; connection: Connection }
  | { kind: "disconnect"; connection: Connection };

export type ConnectionChange = { name?: string; credentials?: Credentials };

export type ConnectionsViewProps = {
  role: Role;
  /** Left out while they load. */
  connections?: Connection[];
  providers?: Provider[];
  loadError?: ApiError | null;
  onRetry?: () => void;
  failure?: Failure | null;
  editing?: Editing | null;
  /** Changes on each dialog opened, so a new one starts empty. */
  editingKey?: number;
  busy?: boolean;
  /** The API's refusal of the open dialog. */
  editError?: ApiError | null;
  onEdit?: (editing: Editing) => void;
  onSave?: (change: ConnectionChange) => void;
  onDisconnect?: () => void;
  onCancel?: () => void;
};

export function ConnectionsView({
  role,
  connections,
  providers,
  loadError,
  onRetry,
  failure,
  editing,
  editingKey = 0,
  busy = false,
  editError,
  onEdit,
  onSave,
  onDisconnect,
  onCancel,
}: ConnectionsViewProps) {
  const admin = canChangeConnections(role);
  // The dialog keeps its words while it fades out, after editing is gone.
  const lastEditing = useRef<Editing | null>(null);
  if (editing) lastEditing.current = editing;
  const shown = editing ?? lastEditing.current;
  const loaded = connections && providers;
  return (
    <SettingsPage
      section="connections"
      facts={
        connections
          ? [connectionCount(connections.length)]
          : loadError
            ? undefined
            : [<SkeletonText size="sm" width={88} />]
      }
    >
      {failure && (
        <Alert status={failure.error.status === 429 ? "warning" : "error"} title={failure.title}>
          {failure.error.message}
        </Alert>
      )}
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
      ) : !loaded ? (
        <ConnectionTableSkeleton />
      ) : (
        <>
          {connections.length > 0 ? (
            <ConnectionTable>
              {connections.map((c) => (
                <ConnectionRow
                  key={c.id}
                  name={c.name}
                  provider={providerTitle(providers, c.provider)}
                  logo={c.provider}
                  connected={<Time date={new Date(c.createdAt)} />}
                  menu={admin && <ConnectionMenu connection={c} providers={providers} onEdit={onEdit} />}
                />
              ))}
            </ConnectionTable>
          ) : (
            !admin && (
              <Card>
                <EmptyState icon={CloudIcon} title={t("No providers connected yet")}>
                  {t("Owners and admins connect the organization's accounts at providers, so deploykit can create servers in them.")}
                </EmptyState>
              </Card>
            )
          )}
          {admin && (
            <ConnectCard
              title={t("Connect a provider")}
              options={providers.map((p) => ({ key: p.name, title: p.title, logo: p.name, about: providerCopy(p.name).about }))}
              empty={t("This install can't connect to any provider.")}
              onConnect={(key) => {
                const provider = providers.find((p) => p.name === key);
                if (provider) onEdit?.({ kind: "connect", provider });
              }}
            />
          )}
        </>
      )}
      <ConnectionDialog
        key={editingKey}
        open={Boolean(editing) && editing?.kind !== "disconnect"}
        editing={shown?.kind === "disconnect" ? null : shown}
        providers={providers}
        busy={busy}
        error={editError ?? null}
        onSave={onSave}
        onCancel={onCancel}
      />
      <Dialog
        open={editing?.kind === "disconnect"}
        onOpenChange={(open) => !open && onCancel?.()}
        title={shown?.kind === "disconnect" && t("Disconnect {name}?", { name: shown.connection.name })}
        description={t("deploykit deletes its credentials. Delete the servers made through it first.")}
        actionLabel={t("Disconnect")}
        busy={busy}
        onAction={onDisconnect}
      />
    </SettingsPage>
  );
}

function ConnectionMenu({ connection: c, providers, onEdit }: { connection: Connection; providers: Provider[]; onEdit?: (editing: Editing) => void }) {
  const fields = providers.find((p) => p.name === c.provider)?.fields ?? [];
  return (
    <Menu>
      <MenuTrigger render={<IconButton icon={MoreIcon} label={t("Actions for {name}", { name: c.name })} size="sm" />} />
      <MenuPopup align="end">
        <MenuItem onClick={() => onEdit?.({ kind: "rename", connection: c })}>{t("Rename")}</MenuItem>
        {fields.length > 0 && <MenuItem onClick={() => onEdit?.({ kind: "replace", connection: c })}>{providerCopy(c.provider).replace}</MenuItem>}
        <MenuSeparator />
        <MenuItem destructive onClick={() => onEdit?.({ kind: "disconnect", connection: c })}>
          {t("Disconnect")}
        </MenuItem>
      </MenuPopup>
    </Menu>
  );
}

function ConnectionDialog({
  open,
  editing,
  providers,
  busy,
  error,
  onSave,
  onCancel,
}: {
  open: boolean;
  editing: Exclude<Editing, { kind: "disconnect" }> | null;
  providers?: Provider[];
  busy: boolean;
  error: ApiError | null;
  onSave?: (change: ConnectionChange) => void;
  onCancel?: () => void;
}) {
  const providerName = editing?.kind === "connect" ? editing.provider.name : editing?.connection.provider;
  const provider = editing?.kind === "connect" ? editing.provider : providers?.find((p) => p.name === providerName);
  const asksName = editing?.kind !== "replace";
  const fields = editing?.kind === "rename" ? [] : (provider?.fields ?? []);
  const copy = providerCopy(providerName ?? "");
  const [name, setName] = useState(editing?.kind === "connect" ? editing.provider.title : (editing?.connection.name ?? ""));
  const [credentials, setCredentials] = useState<Credentials>({});
  const [wrong, setWrong] = useState<ConnectionErrors>({});
  const keys = [...(asksName ? ["name"] : []), ...fields.map((f) => `credentials.${f.key}`)];
  const shown = formErrors(error, keys);

  function save() {
    const errors = { ...(asksName ? checkConnectionName(name) : {}), ...checkCredentials(fields, credentials) };
    setWrong(errors);
    if (Object.values(errors).some(Boolean)) return;
    const change: ConnectionChange = {};
    if (asksName) change.name = name.trim();
    if (fields.length > 0) change.credentials = Object.fromEntries(fields.map((f) => [f.key, credentials[f.key].trim()]));
    onSave?.(change);
  }

  let title = "";
  let description: string | undefined;
  let action = "";
  switch (editing?.kind) {
    case "connect":
      title = t("Connect {provider}", { provider: editing.provider.title });
      description = copy.about;
      action = t("Connect");
      break;
    case "rename":
      title = t("Rename {name}", { name: editing.connection.name });
      description = t("The name tells the organization's connections apart.");
      action = t("Rename");
      break;
    case "replace":
      title = copy.replace;
      description = copy.replaceHelp;
      action = copy.replace;
      break;
  }

  return (
    <Dialog open={open} onOpenChange={(o) => !o && onCancel?.()} title={title} description={description} actionLabel={action} busy={busy} onAction={save}>
      <FormAlert error={shown.alert} />
      {asksName && (
        <Field label={t("Name")} error={wrong.name ?? shown.fields.name}>
          <Input value={name} onChange={(e) => setName(e.target.value)} autoComplete="off" />
        </Field>
      )}
      {fields.map((f) => {
        const key = `credentials.${f.key}`;
        const words = fieldCopy(providerName ?? "", f);
        const props = {
          value: credentials[f.key] ?? "",
          onChange: (e: { target: { value: string } }) => setCredentials((c) => ({ ...c, [f.key]: e.target.value })),
          autoComplete: "off",
          spellCheck: false,
        };
        return (
          <Field key={f.key} label={words.label} hint={words.hint} error={wrong[key] ?? shown.fields[key]}>
            {f.secret ? <PasswordInput mono showLabel={t("Show value")} hideLabel={t("Hide value")} {...props} /> : <Input mono {...props} />}
          </Field>
        );
      })}
    </Dialog>
  );
}

export function Connections() {
  const { organization } = useOrganization();
  const navigate = useNavigate();
  const toast = useToast();
  const [connections, setConnections] = useState<Connection[]>();
  const [providers, setProviders] = useState<Provider[]>();
  const [loadError, setLoadError] = useState<ApiError | null>(null);
  const [attempt, setAttempt] = useState(0);
  const [failure, setFailure] = useState<Failure | null>(null);
  const [editing, setEditing] = useState<Editing | null>(null);
  const [editingKey, setEditingKey] = useState(0);
  const [editError, setEditError] = useState<ApiError | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let cancelled = false;
    Promise.all([api.connections(organization.id), api.providers()])
      .then(([list, catalog]) => {
        if (cancelled) return;
        setConnections(list.connections);
        setProviders(catalog.providers);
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

  function edit(next: Editing) {
    setFailure(null);
    setEditError(null);
    setEditingKey((n) => n + 1);
    setEditing(next);
  }

  function close() {
    if (!busy) setEditing(null);
  }

  async function run(task: () => Promise<void>, refused: (err: ApiError) => void) {
    if (busy) return;
    setBusy(true);
    setEditError(null);
    try {
      await task();
      setEditing(null);
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        navigate("/login", { replace: true });
        return;
      }
      refused(toApiError(err));
    } finally {
      setBusy(false);
    }
  }

  // A refusal of a dialog's values stays in it, to fix there.
  function save(change: ConnectionChange) {
    const e = editing;
    if (!e || e.kind === "disconnect") return;
    run(async () => {
      if (e.kind === "connect") {
        const made = await api.createConnection(organization.id, e.provider.name, change.name ?? "", change.credentials ?? {});
        setConnections((list) => [...(list ?? []), made]);
        toast.add({ title: t("{name} connected", { name: made.name }) });
        return;
      }
      const updated = await api.updateConnection(organization.id, e.connection.id, change);
      setConnections((list) => list?.map((c) => (c.id === updated.id ? updated : c)));
      toast.add({ title: e.kind === "rename" ? t("Connection renamed") : t("{name} has new credentials", { name: updated.name }) });
    }, setEditError);
  }

  function disconnect() {
    const e = editing;
    if (e?.kind !== "disconnect") return;
    run(
      async () => {
        await api.deleteConnection(organization.id, e.connection.id);
        setConnections((list) => list?.filter((c) => c.id !== e.connection.id));
        toast.add({ title: t("{name} disconnected", { name: e.connection.name }) });
      },
      (error) => {
        setEditing(null);
        setFailure({ title: t("Couldn't disconnect {name}", { name: e.connection.name }), error });
      },
    );
  }

  return (
    <ConnectionsView
      role={organization.role}
      connections={connections}
      providers={providers}
      loadError={loadError}
      onRetry={() => {
        setLoadError(null);
        setAttempt((n) => n + 1);
      }}
      failure={failure}
      editing={editing}
      editingKey={editingKey}
      busy={busy}
      editError={editError}
      onEdit={edit}
      onSave={save}
      onDisconnect={disconnect}
      onCancel={close}
    />
  );
}
