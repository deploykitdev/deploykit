import { useEffect, useState } from "react";
import { useNavigate } from "react-router";
import { api, ApiError, toApiError, type Session } from "../../api";
import { Alert } from "../../components/Alert";
import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { Card, CardFooter } from "../../components/Card";
import { cx } from "../../components/cx";
import { ActionCell, ActionHeader, Cell, DataTable, foldCell, foldTitle, HeaderCell, Row, RowTitle, TableBody, TableHead } from "../../components/DataTable";
import { SkeletonGroup, SkeletonText } from "../../components/Skeleton";
import { Time } from "../../components/Time";
import { useToast } from "../../components/Toast";
import { t } from "../../lang";
import { limits } from "../../limits.gen";
import { useShell } from "../Shell";
import { AccountPage } from "./AccountPage";
import { deviceName } from "./device";

// The device column takes half the table and truncates, so a long name or
// address never pushes the other columns out of the card.
const deviceCell = cx(foldTitle, "sm:w-1/2 sm:max-w-0");

type Failure = { title: string; error: ApiError };

export type SessionsViewProps = {
  /** The user's sessions as the API last listed them; left out while they load. */
  sessions?: Session[];
  /** The ID of this device's session. */
  current: string;
  loadError?: ApiError | null;
  onRetry?: () => void;
  loggingOut?: ReadonlySet<string>;
  loggingOutOthers?: boolean;
  failure?: Failure | null;
  onLogOut?: (session: Session) => void;
  onLogOutOthers?: () => void;
};

export function SessionsView({
  sessions,
  current,
  loadError,
  onRetry,
  loggingOut = new Set(),
  loggingOutOthers,
  failure,
  onLogOut,
  onLogOutOthers,
}: SessionsViewProps) {
  const others = sessions?.filter((s) => s.id !== current) ?? [];
  return (
    <AccountPage
      section="sessions"
      facts={
        sessions
          ? [t("{n, plural, one {# device} other {# devices}} signed in", { n: sessions.length })]
          : loadError
            ? undefined
            : [<SkeletonText size="sm" width={136} />]
      }
      actions={
        others.length > 0 && (
          <Button busy={loggingOutOthers} busyLabel={t("Logging out")} onClick={onLogOutOthers}>
            {t("Log out other devices")}
          </Button>
        )
      }
    >
      {/* A refusal is fixed here, by trying again, so it is an Alert, not a toast. */}
      {failure && (
        <Alert status={failure.error.status === 429 ? "warning" : "error"} title={failure.title}>
          {failure.error.message}
        </Alert>
      )}
      {loadError ? (
        <Alert
          status="error"
          title={t("Couldn't load your devices")}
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
          {sessions ? (
            <DataTable>
              <SessionsHead />
              <TableBody>
                {sessions.map((s) => (
                  <SessionRow key={s.id} session={s} here={s.id === current} busy={loggingOut.has(s.id)} onLogOut={onLogOut} />
                ))}
              </TableBody>
            </DataTable>
          ) : (
            <SkeletonGroup label={t("Loading devices")}>
              <DataTable aria-hidden>
                <SessionsHead />
                <TableBody>
                  {[40, 32, 36].map((w) => (
                    <Row key={w}>
                      <Cell className={deviceCell}>
                        <SkeletonText size="sm" width={`${w}%`} />
                        <SkeletonText size="xs" width={`${w - 12}%`} className="mt-0.5" />
                      </Cell>
                      <Cell className={foldCell}>
                        <SkeletonText width={72} />
                      </Cell>
                      <Cell className={foldCell}>
                        <SkeletonText width={48} />
                      </Cell>
                      <Cell />
                    </Row>
                  ))}
                </TableBody>
              </DataTable>
            </SkeletonGroup>
          )}
          <CardFooter
            note={t("A device you haven't used for {days, plural, one {# day} other {# days}} is logged out on its own.", { days: limits.sessionIdleDays })}
            className="justify-start"
          />
        </Card>
      )}
    </AccountPage>
  );
}

function SessionsHead() {
  return (
    <TableHead className={foldCell}>
      <HeaderCell>{t("Device")}</HeaderCell>
      <HeaderCell className={foldCell}>{t("Last active")}</HeaderCell>
      <HeaderCell className={foldCell}>{t("Signed in")}</HeaderCell>
      <ActionHeader />
    </TableHead>
  );
}

function SessionRow({ session: s, here, busy, onLogOut }: { session: Session; here: boolean; busy: boolean; onLogOut?: (session: Session) => void }) {
  const name = deviceName(s.userAgent);
  const active = new Date(s.activeAt);
  // Sessions from before addresses were kept have none to show.
  const client = s.client && <span className="font-mono">{s.client}</span>;
  const lastActive = here ? (
    t("Active now")
  ) : (
    <>
      {t("Active")} <Time date={active} />
    </>
  );
  const label = t("Log out {device}", { device: name });
  return (
    <Row>
      <Cell className={deviceCell}>
        <RowTitle
          title={
            <span className="flex min-w-0 items-center gap-2">
              <span className="truncate">{name}</span>
              {here && <Badge>{t("This device")}</Badge>}
            </span>
          }
          meta={client ? [client] : undefined}
          folded={client ? [lastActive, client] : [lastActive]}
        />
      </Cell>
      <Cell className={cx(foldCell, "whitespace-nowrap")}>{here ? t("Now") : <Time date={active} />}</Cell>
      <Cell className={cx(foldCell, "whitespace-nowrap")}>
        <Time date={new Date(s.createdAt)} />
      </Cell>
      {/* This device logs out from the account menu. */}
      <ActionCell label={label}>
        {!here && (
          <Button size="sm" aria-label={label} busy={busy} busyLabel={t("Logging out")} onClick={() => onLogOut?.(s)}>
            {t("Log out")}
          </Button>
        )}
      </ActionCell>
    </Row>
  );
}

export function Sessions() {
  const { sessionId } = useShell();
  const navigate = useNavigate();
  const toast = useToast();
  const [sessions, setSessions] = useState<Session[]>();
  const [loadError, setLoadError] = useState<ApiError | null>(null);
  const [attempt, setAttempt] = useState(0);
  const [loggingOut, setLoggingOut] = useState<ReadonlySet<string>>(new Set());
  const [loggingOutOthers, setLoggingOutOthers] = useState(false);
  const [failure, setFailure] = useState<Failure | null>(null);

  // The list as the server has it when the page opens; it isn't polled.
  useEffect(() => {
    let cancelled = false;
    api
      .sessions()
      .then((list) => !cancelled && setSessions(list.sessions))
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

  function retry() {
    setLoadError(null);
    setAttempt((n) => n + 1);
  }

  function refused(err: unknown, title: string) {
    if (err instanceof ApiError && err.status === 401) {
      navigate("/login", { replace: true });
      return;
    }
    setFailure({ title, error: toApiError(err) });
  }

  async function logOut(s: Session) {
    if (loggingOut.has(s.id)) return;
    const name = deviceName(s.userAgent);
    setLoggingOut((ids) => new Set(ids).add(s.id));
    setFailure(null);
    try {
      await api.logOutSession(s.id).catch((err) => {
        // Gone already, such as one the server logged out for being idle: what was asked for.
        if (!(err instanceof ApiError && err.status === 404)) throw err;
      });
      setSessions((list) => list?.filter((x) => x.id !== s.id));
      toast.add({ title: t("{device} logged out", { device: name }) });
    } catch (err) {
      refused(err, t("Couldn't log out {device}", { device: name }));
    } finally {
      setLoggingOut((ids) => {
        const next = new Set(ids);
        next.delete(s.id);
        return next;
      });
    }
  }

  async function logOutOthers() {
    if (loggingOutOthers) return;
    setLoggingOutOthers(true);
    setFailure(null);
    try {
      await api.logOutOtherSessions();
      setSessions((list) => list?.filter((x) => x.id === sessionId));
      toast.add({ title: t("Other devices logged out"), description: t("Only this device is still signed in.") });
    } catch (err) {
      refused(err, t("Couldn't log out your other devices"));
    } finally {
      setLoggingOutOthers(false);
    }
  }

  return (
    <SessionsView
      sessions={sessions}
      current={sessionId}
      loadError={loadError}
      onRetry={retry}
      loggingOut={loggingOut}
      loggingOutOthers={loggingOutOthers}
      failure={failure}
      onLogOut={logOut}
      onLogOutOthers={logOutOthers}
    />
  );
}
