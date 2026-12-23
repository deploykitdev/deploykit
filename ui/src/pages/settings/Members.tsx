import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router";
import { api, ApiError, toApiError, type Member, type MemberOrganization, type Role } from "../../api";
import { Alert } from "../../components/Alert";
import { Avatar } from "../../components/Avatar";
import { Button } from "../../components/Button";
import { Card, CardFooter } from "../../components/Card";
import { cx } from "../../components/cx";
import { ActionCell, ActionHeader, Cell, DataTable, foldCell, foldTitle, HeaderCell, Row, RowTitle, TableBody, TableHead } from "../../components/DataTable";
import { Dialog } from "../../components/Dialog";
import { Select } from "../../components/Select";
import { SkeletonGroup, SkeletonText } from "../../components/Skeleton";
import { Time } from "../../components/Time";
import { useToast } from "../../components/Toast";
import { t } from "../../lang";
import { useOrganization } from "../organization/OrganizationLayout";
import { canChangeMember, canRemoveMember, roleOrder, roles } from "../organization/roles";
import { useShell } from "../Shell";
import { SettingsPage } from "./SettingsPage";

const memberCell = cx(foldTitle, "sm:w-1/2 sm:max-w-0");

type Failure = { title: string; error: ApiError };

export type MembersViewProps = {
  organization: MemberOrganization;
  userId: string;
  members?: Member[];
  loadError?: ApiError | null;
  onRetry?: () => void;
  busy?: ReadonlySet<string>;
  failure?: Failure | null;
  onRoleChange?: (member: Member, role: Role) => void;
  onRemove?: (member: Member) => void;
  confirming?: Member | null;
  onConfirm?: () => void;
  onCancel?: () => void;
};

export function MembersView({
  organization,
  userId,
  members,
  loadError,
  onRetry,
  busy = new Set(),
  failure,
  onRoleChange,
  onRemove,
  confirming,
  onConfirm,
  onCancel,
}: MembersViewProps) {
  const me = members?.find((m) => m.userId === userId);
  const owners = members?.filter((m) => m.role === "owner").length ?? 0;
  // The dialog keeps its words while it fades out, after confirming is gone.
  const lastConfirming = useRef<Member | null>(null);
  if (confirming) lastConfirming.current = confirming;
  const shown = confirming ?? lastConfirming.current;
  const leaving = shown?.userId === userId;
  return (
    <SettingsPage
      section="members"
      facts={members ? [t("{n, plural, one {# member} other {# members}}", { n: members.length })] : loadError ? undefined : [<SkeletonText size="sm" width={88} />]}
    >
      {failure && (
        <Alert status={failure.error.status === 429 ? "warning" : "error"} title={failure.title}>
          {failure.error.message}
        </Alert>
      )}
      {loadError ? (
        <Alert
          status="error"
          title={t("Couldn't load the members")}
          action={
            <Button size="sm" onClick={onRetry}>
              {t("Try again")}
            </Button>
          }
        >
          {loadError.message}
        </Alert>
      ) : (
        <Card>
          {members && me ? (
            <DataTable>
              <MembersHead />
              <TableBody>
                {members.map((m) => (
                  <MemberRow
                    key={m.id}
                    member={m}
                    me={me}
                    lastOwner={m.role === "owner" && owners === 1}
                    busy={busy.has(m.id)}
                    onRoleChange={onRoleChange}
                    onRemove={onRemove}
                  />
                ))}
              </TableBody>
            </DataTable>
          ) : (
            <SkeletonGroup label={t("Loading members")}>
              <DataTable aria-hidden>
                <MembersHead />
                <TableBody>
                  {[36, 44, 30].map((w) => (
                    <Row key={w}>
                      <Cell className={memberCell}>
                        <SkeletonText size="sm" width={`${w}%`} />
                        <SkeletonText size="xs" width={`${w + 8}%`} className="mt-0.5" />
                      </Cell>
                      <Cell className={foldCell}>
                        <SkeletonText width={64} />
                      </Cell>
                      <Cell className={foldCell}>
                        <SkeletonText width={72} />
                      </Cell>
                      <Cell />
                    </Row>
                  ))}
                </TableBody>
              </DataTable>
            </SkeletonGroup>
          )}
          {members && <CardFooter note={t("Showing {n, plural, one {# member} other {all # members}}", { n: members.length })} className="justify-start" />}
        </Card>
      )}
      <Dialog
        open={Boolean(confirming)}
        onOpenChange={(open) => !open && onCancel?.()}
        title={
          shown &&
          (leaving ? t("Leave {organization}?", { organization: organization.name }) : t("Remove {name}?", { name: shown.user.name }))
        }
        description={
          shown &&
          (leaving
            ? t("You lose access to its servers and apps at once.")
            : t("They lose access to {organization} and its servers and apps at once.", { organization: organization.name }))
        }
        actionLabel={leaving ? t("Leave organization") : t("Remove member")}
        busy={confirming ? busy.has(confirming.id) : false}
        onAction={onConfirm}
      />
    </SettingsPage>
  );
}

function MembersHead() {
  return (
    <TableHead className={foldCell}>
      <HeaderCell>{t("Member")}</HeaderCell>
      <HeaderCell className={foldCell}>{t("Role")}</HeaderCell>
      <HeaderCell className={foldCell}>{t("Joined")}</HeaderCell>
      <ActionHeader />
    </TableHead>
  );
}

function MemberRow({
  member: m,
  me,
  lastOwner,
  busy,
  onRoleChange,
  onRemove,
}: {
  member: Member;
  me: Member;
  lastOwner: boolean;
  busy: boolean;
  onRoleChange?: (member: Member, role: Role) => void;
  onRemove?: (member: Member) => void;
}) {
  const words = roles();
  const you = m.id === me.id;
  const choices = lastOwner ? [] : roleOrder.filter((r) => r !== m.role && canChangeMember(me, m, r));
  const joined = new Date(m.createdAt);
  const removeLabel = you ? t("Leave organization") : t("Remove {name}", { name: m.user.name });
  return (
    <Row>
      <Cell className={memberCell}>
        <span className="flex min-w-0 items-center gap-3">
          <Avatar name={m.user.name} src={m.user.avatarUrl} size={32} />
          <RowTitle
            title={
              <span className="flex min-w-0 items-center gap-1">
                <span className="truncate">{m.user.name}</span>
                {you && <span className="shrink-0 font-normal text-muted">{t("(you)")}</span>}
              </span>
            }
            meta={[m.user.email]}
            folded={[words[m.role].label, m.user.email]}
          />
        </span>
      </Cell>
      <Cell className={foldCell}>
        {choices.length > 0 ? (
          <Select
            aria-label={t("Role of {name}", { name: m.user.name })}
            value={m.role}
            disabled={busy}
            className="w-32"
            onValueChange={(v) => v && v !== m.role && onRoleChange?.(m, v as Role)}
            options={[m.role, ...choices]
              .sort((a, b) => roleOrder.indexOf(a) - roleOrder.indexOf(b))
              .map((r) => ({ value: r, label: words[r].label, hint: words[r].can }))}
          />
        ) : (
          <span className="px-2.5">{words[m.role].label}</span>
        )}
      </Cell>
      <Cell className={cx(foldCell, "whitespace-nowrap")}>
        <Time date={joined} />
      </Cell>
      <ActionCell label={removeLabel}>
        {canRemoveMember(me, m) && !lastOwner && (
          <Button size="sm" variant="danger" aria-label={removeLabel} disabled={busy} onClick={() => onRemove?.(m)}>
            {you ? t("Leave") : t("Remove")}
          </Button>
        )}
      </ActionCell>
    </Row>
  );
}

function roleChanged(name: string, role: Role) {
  switch (role) {
    case "owner":
      return t("{name} is now an owner", { name });
    case "admin":
      return t("{name} is now an admin", { name });
    case "member":
      return t("{name} is now a member", { name });
  }
}

export function Members() {
  const { organization, setOrganization } = useOrganization();
  const { user, reloadOrganizations } = useShell();
  const navigate = useNavigate();
  const toast = useToast();
  const [members, setMembers] = useState<Member[]>();
  const [loadError, setLoadError] = useState<ApiError | null>(null);
  const [attempt, setAttempt] = useState(0);
  const [busy, setBusy] = useState<ReadonlySet<string>>(new Set());
  const [failure, setFailure] = useState<Failure | null>(null);
  const [confirming, setConfirming] = useState<Member | null>(null);

  useEffect(() => {
    let cancelled = false;
    api
      .members(organization.id)
      .then((list) => !cancelled && setMembers(list.members))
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

  function retry() {
    setLoadError(null);
    setAttempt((n) => n + 1);
  }

  function setBusyFor(id: string, on: boolean) {
    setBusy((ids) => {
      const next = new Set(ids);
      if (on) next.add(id);
      else next.delete(id);
      return next;
    });
  }

  function refused(err: unknown, title: string) {
    if (err instanceof ApiError && err.status === 401) {
      navigate("/login", { replace: true });
      return;
    }
    setFailure({ title, error: toApiError(err) });
  }

  async function changeRole(m: Member, role: Role) {
    if (busy.has(m.id)) return;
    setBusyFor(m.id, true);
    setFailure(null);
    try {
      const updated = await api.updateMember(organization.id, m.id, role);
      setMembers((list) => list?.map((x) => (x.id === updated.id ? updated : x)));
      if (updated.userId === user.id) setOrganization({ ...organization, role: updated.role });
      toast.add({ title: roleChanged(m.user.name, updated.role) });
    } catch (err) {
      refused(err, t("Couldn't change the role of {name}", { name: m.user.name }));
    } finally {
      setBusyFor(m.id, false);
    }
  }

  async function remove() {
    const m = confirming;
    if (!m || busy.has(m.id)) return;
    const leaving = m.userId === user.id;
    setBusyFor(m.id, true);
    setFailure(null);
    try {
      await api.removeMember(organization.id, m.id);
      if (leaving) {
        // The list first, so the dashboard doesn't open on the organization just left.
        await reloadOrganizations().catch(() => {});
        toast.add({ title: t("You left {organization}", { organization: organization.name }) });
        navigate("/", { replace: true });
        return;
      }
      setMembers((list) => list?.filter((x) => x.id !== m.id));
      setConfirming(null);
      toast.add({ title: t("{name} removed", { name: m.user.name }) });
    } catch (err) {
      setConfirming(null);
      refused(err, leaving ? t("Couldn't leave {organization}", { organization: organization.name }) : t("Couldn't remove {name}", { name: m.user.name }));
    } finally {
      setBusyFor(m.id, false);
    }
  }

  return (
    <MembersView
      organization={organization}
      userId={user.id}
      members={members}
      loadError={loadError}
      onRetry={retry}
      busy={busy}
      failure={failure}
      onRoleChange={changeRole}
      onRemove={(m) => {
        setFailure(null);
        setConfirming(m);
      }}
      confirming={confirming}
      onConfirm={remove}
      onCancel={() => setConfirming(null)}
    />
  );
}
