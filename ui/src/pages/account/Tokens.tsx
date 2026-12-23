import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router";
import { api, ApiError, formErrors, toApiError, type AccessToken, type CreatedAccessToken, type NewAccessToken } from "../../api";
import { Alert } from "../../components/Alert";
import { Button, IconButton } from "../../components/Button";
import { Card, CardFooter } from "../../components/Card";
import { CopyField } from "../../components/CopyField";
import { cx } from "../../components/cx";
import { ActionCell, ActionHeader, Cell, DataTable, foldCell, foldTitle, HeaderCell, Row, RowTitle, TableBody, TableHead } from "../../components/DataTable";
import { Dialog } from "../../components/Dialog";
import { EmptyState } from "../../components/EmptyState";
import { Field } from "../../components/Field";
import { AddIcon, MoreIcon, TokenIcon } from "../../components/icons";
import { Input } from "../../components/Input";
import { Menu, MenuItem, MenuPopup, MenuTrigger } from "../../components/Menu";
import { Select } from "../../components/Select";
import { SkeletonGroup, SkeletonText } from "../../components/Skeleton";
import { StatusLabel } from "../../components/StatusLabel";
import { Time } from "../../components/Time";
import { useToast } from "../../components/Toast";
import { formatDate } from "../../format";
import { t } from "../../lang";
import { limits } from "../../limits.gen";
import { AccountPage, FormAlert } from "./AccountPage";
import { checkToken, type TokenErrors } from "./checks";
import { defaultExpiry, expiryDate, expiryLabel, expiryOrder, tokenState, type Expiry, type TokenState } from "./expiry";

const tokenCell = cx(foldTitle, "sm:w-2/5 sm:max-w-0");

type Failure = { title: string; error: ApiError };

export type Editing = { kind: "create" } | { kind: "created"; result: CreatedAccessToken } | { kind: "delete"; token: AccessToken };

export type CreateValues = { name?: string; expiry?: Expiry; errors?: TokenErrors };

export type TokensViewProps = {
  /** Left out while they load. */
  tokens?: AccessToken[];
  loadError?: ApiError | null;
  onRetry?: () => void;
  failure?: Failure | null;
  editing?: Editing | null;
  /** Changes on each dialog opened, so a new one starts empty. */
  editingKey?: number;
  /** Fills the create dialog as if typed. */
  createValues?: CreateValues;
  busy?: boolean;
  /** The API's refusal of the open dialog. */
  editError?: ApiError | null;
  onEdit?: (editing: Editing) => void;
  onCreate?: (token: NewAccessToken) => void;
  onDelete?: () => void;
  onCancel?: () => void;
};

export function TokensView({
  tokens,
  loadError,
  onRetry,
  failure,
  editing,
  editingKey = 0,
  createValues,
  busy = false,
  editError,
  onEdit,
  onCreate,
  onDelete,
  onCancel,
}: TokensViewProps) {
  // The dialog keeps its words while it fades out, after editing is gone.
  const lastEditing = useRef<Editing | null>(null);
  if (editing) lastEditing.current = editing;
  const shown = editing ?? lastEditing.current;
  const now = new Date();
  const states = tokens?.map((tok) => tokenState(tok, now)) ?? [];
  const soon = states.filter((s) => s === "soon").length;
  const expired = states.filter((s) => s === "expired").length;
  const createButton = (size: "md" | "lg") => (
    <Button variant="primary" size={size} icon={AddIcon} onClick={() => onEdit?.({ kind: "create" })}>
      {t("Create token")}
    </Button>
  );
  return (
    <AccountPage
      section="tokens"
      facts={
        tokens
          ? tokens.length > 0
            ? [
                t("{n, plural, one {# token} other {# tokens}}", { n: tokens.length }),
                soon > 0 && <span className="text-fg">{t("{n, plural, one {# expires soon} other {# expire soon}}", { n: soon })}</span>,
                expired > 0 && <span className="text-fg">{t("{n, plural, one {# expired} other {# expired}}", { n: expired })}</span>,
              ]
            : undefined
          : loadError
            ? undefined
            : [<SkeletonText size="sm" width={64} />]
      }
      actions={tokens && tokens.length > 0 && createButton("md")}
    >
      {failure && (
        <Alert status={failure.error.status === 429 ? "warning" : "error"} title={failure.title}>
          {failure.error.message}
        </Alert>
      )}
      {loadError ? (
        <Alert
          status="error"
          title={t("Couldn't load your tokens")}
          action={
            <Button size="sm" onClick={onRetry}>
              {t("Try again")}
            </Button>
          }
        >
          {loadError.message}
        </Alert>
      ) : !tokens ? (
        <Card>
          <SkeletonGroup label={t("Loading tokens")}>
            <DataTable aria-hidden>
              <TokensHead />
              <TableBody>
                {[44, 36].map((w) => (
                  <Row key={w}>
                    <Cell className={tokenCell}>
                      <SkeletonText size="sm" width={`${w}%`} />
                      <SkeletonText size="xs" width={32} className="mt-0.5" />
                    </Cell>
                    {[56, 56, 56].map((cw, i) => (
                      <Cell key={i} className={foldCell}>
                        <SkeletonText width={cw} />
                      </Cell>
                    ))}
                    <Cell />
                  </Row>
                ))}
              </TableBody>
            </DataTable>
          </SkeletonGroup>
        </Card>
      ) : tokens.length === 0 ? (
        <Card>
          <EmptyState icon={TokenIcon} title={t("No API tokens yet")} actions={createButton("lg")}>
            {t("A token lets the deploykit CLI and your scripts act as you, in all your organizations.")}
          </EmptyState>
        </Card>
      ) : (
        <Card>
          <DataTable>
            <TokensHead />
            <TableBody>
              {tokens.map((tok, i) => (
                <TokenRow key={tok.id} token={tok} state={states[i]} onDelete={() => onEdit?.({ kind: "delete", token: tok })} />
              ))}
            </TableBody>
          </DataTable>
          <CardFooter
            note={t("Each token acts as you in all your organizations. You can keep up to {max, plural, one {# token} other {# tokens}}, expired ones included.", {
              max: limits.accessTokensMax,
            })}
            className="justify-start"
          />
        </Card>
      )}
      <CreateTokenDialog
        key={editingKey}
        open={editing?.kind === "create" || editing?.kind === "created"}
        initial={createValues}
        busy={busy}
        error={editError ?? null}
        created={shown?.kind === "created" ? shown.result : null}
        onCreate={onCreate}
        onClose={onCancel}
      />
      <Dialog
        open={editing?.kind === "delete"}
        onOpenChange={(open) => !open && onCancel?.()}
        title={shown?.kind === "delete" && t("Delete {name}?", { name: shown.token.name })}
        description={t("Programs that use it stop working at once. This can't be undone.")}
        actionLabel={t("Delete token")}
        busy={busy}
        onAction={onDelete}
      />
    </AccountPage>
  );
}

function TokensHead() {
  return (
    <TableHead className={foldCell}>
      <HeaderCell>{t("Token")}</HeaderCell>
      <HeaderCell className={foldCell}>{t("Last used")}</HeaderCell>
      <HeaderCell className={foldCell}>{t("Expires")}</HeaderCell>
      <HeaderCell className={foldCell}>{t("Created")}</HeaderCell>
      <ActionHeader />
    </TableHead>
  );
}

function TokenRow({ token: tok, state, onDelete }: { token: AccessToken; state: TokenState; onDelete: () => void }) {
  const used = tok.usedAt && new Date(tok.usedAt);
  const expires = tok.expiresAt && new Date(tok.expiresAt);
  const hint = <span className="font-mono">…{tok.hint}</span>;
  const label = t("Actions for {name}", { name: tok.name });

  function expiry(size: "md" | "sm") {
    if (!expires) return null;
    if (state === "expired") {
      return (
        <StatusLabel kind="error" size={size}>
          <span>
            {t("Expired")} <Time date={expires} />
          </span>
        </StatusLabel>
      );
    }
    if (state === "soon") {
      return (
        <StatusLabel kind="warning" size={size}>
          {size === "sm" ? (
            <span>
              {t("Expires")} <Time date={expires} />
            </span>
          ) : (
            <Time date={expires} />
          )}
        </StatusLabel>
      );
    }
    return null;
  }

  const folded = expiry("sm") ?? (used ? (
    <>
      {t("Used")} <Time date={used} />
    </>
  ) : (
    t("Never used")
  ));

  return (
    <Row>
      <Cell className={tokenCell}>
        <RowTitle title={<span className="block truncate">{tok.name}</span>} meta={[hint]} folded={[folded, hint]} />
      </Cell>
      <Cell className={cx(foldCell, "whitespace-nowrap")}>{used ? <Time date={used} /> : <span className="text-muted">{t("Never")}</span>}</Cell>
      <Cell className={cx(foldCell, "whitespace-nowrap")}>
        {expiry("md") ?? (expires ? <Time date={expires} /> : <span className="text-muted">{t("Never")}</span>)}
      </Cell>
      <Cell className={cx(foldCell, "whitespace-nowrap")}>
        <Time date={new Date(tok.createdAt)} />
      </Cell>
      <ActionCell label={label}>
        <Menu>
          <MenuTrigger render={<IconButton icon={MoreIcon} label={label} size="sm" />} />
          <MenuPopup align="end">
            <MenuItem destructive onClick={onDelete}>
              {t("Delete")}
            </MenuItem>
          </MenuPopup>
        </Menu>
      </ActionCell>
    </Row>
  );
}

function CreateTokenDialog({
  open,
  initial,
  busy,
  error,
  created,
  onCreate,
  onClose,
}: {
  open: boolean;
  initial?: CreateValues;
  busy: boolean;
  error: ApiError | null;
  created: CreatedAccessToken | null;
  onCreate?: (token: NewAccessToken) => void;
  onClose?: () => void;
}) {
  const [name, setName] = useState(initial?.name ?? "");
  const [expiry, setExpiry] = useState<Expiry>(initial?.expiry ?? defaultExpiry);
  const [wrong, setWrong] = useState<TokenErrors>(initial?.errors ?? {});
  const shown = formErrors(error, ["name", "expiresAt"]);
  const until = expiryDate(expiry, new Date());

  if (created) {
    return (
      <Dialog
        open={open}
        onOpenChange={(o) => !o && onClose?.()}
        title={t("{name} created", { name: created.token.name })}
        description={t("Copy the token now. It won't be shown again.")}
        actionLabel={t("Done")}
        onAction={onClose}
        result
      >
        <Field label={t("Token")}>
          <CopyField value={created.secret} copyLabel={t("Copy token")} autoFocus />
        </Field>
      </Dialog>
    );
  }

  function submit() {
    const errors = checkToken(name);
    setWrong(errors);
    if (Object.values(errors).some(Boolean)) return;
    onCreate?.({ name: name.trim(), expiresAt: expiryDate(expiry, new Date())?.toISOString() });
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => !o && onClose?.()}
      title={t("Create token")}
      description={t("It acts as you in all your organizations, from the deploykit CLI or a script.")}
      actionLabel={t("Create token")}
      busy={busy}
      onAction={submit}
    >
      <FormAlert error={shown.alert} />
      <Field label={t("Name")} hint={t("What it's for, so you can tell your tokens apart.")} error={wrong.name ?? shown.fields.name}>
        <Input name="name" value={name} onChange={(e) => setName(e.target.value)} placeholder={t("GitHub Actions deploy")} autoComplete="off" />
      </Field>
      <Field
        label={t("Expiry")}
        hint={until ? t("It stops working on {date}.", { date: formatDate(until) }) : t("It works until you delete it.")}
        error={shown.fields.expiresAt}
      >
        <Select
          options={expiryOrder.map((e) => ({ value: e, label: expiryLabel(e) }))}
          value={expiry}
          onValueChange={(v) => v && setExpiry(v as Expiry)}
        />
      </Field>
    </Dialog>
  );
}

export function Tokens() {
  const navigate = useNavigate();
  const toast = useToast();
  const [tokens, setTokens] = useState<AccessToken[]>();
  const [loadError, setLoadError] = useState<ApiError | null>(null);
  const [attempt, setAttempt] = useState(0);
  const [failure, setFailure] = useState<Failure | null>(null);
  const [editing, setEditing] = useState<Editing | null>(null);
  const [editingKey, setEditingKey] = useState(0);
  const [editError, setEditError] = useState<ApiError | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let cancelled = false;
    api
      .accessTokens()
      .then((list) => !cancelled && setTokens(list.tokens))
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

  function create(token: NewAccessToken) {
    run(async () => {
      const made = await api.createAccessToken(token);
      setTokens((list) => [made.token, ...(list ?? [])]);
      setEditing({ kind: "created", result: made });
    }, setEditError);
  }

  function remove() {
    const e = editing;
    if (e?.kind !== "delete") return;
    run(
      async () => {
        await api.deleteAccessToken(e.token.id).catch((err) => {
          if (!(err instanceof ApiError && err.status === 404)) throw err;
        });
        setTokens((list) => list?.filter((x) => x.id !== e.token.id));
        toast.add({ title: t("{name} deleted", { name: e.token.name }) });
        setEditing(null);
      },
      (error) => {
        setEditing(null);
        setFailure({ title: t("Couldn't delete {name}", { name: e.token.name }), error });
      },
    );
  }

  return (
    <TokensView
      tokens={tokens}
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
      onCreate={create}
      onDelete={remove}
      onCancel={close}
    />
  );
}
