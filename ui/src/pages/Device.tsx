import { useEffect, useState, type FormEvent } from "react";
import { useNavigate, useSearchParams } from "react-router";
import { api, ApiError, toApiError, type DeviceLogin, type User } from "../api";
import { Alert } from "../components/Alert";
import { AuthForm, AuthLayout } from "../components/AuthLayout";
import { Button } from "../components/Button";
import { Field } from "../components/Field";
import { Input } from "../components/Input";
import { KeyValueList } from "../components/KeyValueList";
import { Link } from "../components/Link";
import { mono, MonoText } from "../components/MonoText";
import { Time } from "../components/Time";
import { t } from "../lang";
import { limits } from "../limits.gen";
import { accountPath } from "./account/sections";
import { logInForDevice } from "./afterLogIn";
import { ConfirmGate } from "./Confirm";
import { asTerminalShows } from "./deviceCode";

export type DeviceStep =
  | { kind: "code" }
  | { kind: "decide"; code: string; login: DeviceLogin }
  | { kind: "approved" }
  | { kind: "refused" };

export type DeviceViewProps = {
  step: DeviceStep;
  email?: string;
  error?: ApiError | null;
  pending?: "continue" | "approve" | "refuse" | null;
  onCode?: (code: string) => void;
  onApprove?: () => void;
  onRefuse?: () => void;
};

export function DeviceView({ step, email = "", error, pending, onCode, onApprove, onRefuse }: DeviceViewProps) {
  const documentTitle = t("Log in a device");
  switch (step.kind) {
    case "code":
      return (
        <AuthLayout title={documentTitle}>
          <CodeForm error={error} pending={pending === "continue"} onCode={onCode} />
        </AuthLayout>
      );
    case "decide":
      return (
        <AuthLayout
          title={t("Approve this login?")}
          documentTitle={documentTitle}
          subtitle={t("The device will act as you ({email}) in all your organizations, for {n, plural, one {# day} other {# days}}.", {
            email,
            n: limits.deviceLoginTokenDays,
          })}
        >
          <AuthForm
            error={error}
            action={t("Approve")}
            busyAction={t("Approving")}
            pending={pending === "approve"}
            onSubmit={(e) => {
              e.preventDefault();
              onApprove?.();
            }}
          >
            <KeyValueList
              items={[
                { label: t("Code"), value: asTerminalShows(step.code), mono: true },
                { label: t("Calls itself"), value: step.login.name },
                { label: t("Address"), value: step.login.client, mono: true },
                { label: t("Asked"), value: <Time date={new Date(step.login.createdAt)} /> },
              ]}
            />
            <Alert status="warning" title={t("Did you start this login yourself?")}>
              <MonoText>
                {t("Approve it only if you just ran {command} and it shows this code. If someone sent you the link or the code, refuse: they would get your access.", {
                  command: mono("deployctl login"),
                })}
              </MonoText>
            </Alert>
          </AuthForm>
          <Button size="xl" busy={pending === "refuse"} busyLabel={t("Refusing")} onClick={onRefuse} className="mt-3 w-full">
            {t("Refuse")}
          </Button>
        </AuthLayout>
      );
    case "approved":
      return (
        <AuthLayout title={t("Login approved")} documentTitle={documentTitle} subtitle={t("Go back to your terminal. You can close this page.")}>
          <p className="text-sm text-muted">
            {t("Want to end it later?")} <Link to={accountPath("tokens")}>{t("See your API tokens")}</Link>
          </p>
        </AuthLayout>
      );
    case "refused":
      return (
        <AuthLayout title={t("Login refused")} documentTitle={documentTitle} subtitle={t("The device got no access. You can close this page.")}>
          <Link to="/">{t("Go to the dashboard")}</Link>
        </AuthLayout>
      );
  }
}

function CodeForm({ error, pending, onCode }: { error?: ApiError | null; pending: boolean; onCode?: (code: string) => void }) {
  const [missing, setMissing] = useState(false);
  const wrong = error?.code === "not_found";

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const code = String(new FormData(event.currentTarget).get("code")).trim();
    setMissing(!code);
    if (code) onCode?.(code);
  }

  return (
    <AuthForm error={wrong ? null : error} action={t("Continue")} busyAction={t("Checking")} pending={pending} onSubmit={submit}>
      <Field
        label={t("Code")}
        size="lg"
        hint={t("The one your terminal shows.")}
        error={missing ? t("Enter the code.") : wrong ? error.message : undefined}
      >
        <Input size="lg" mono name="code" autoFocus autoComplete="off" autoCapitalize="characters" spellCheck={false} />
      </Field>
    </AuthForm>
  );
}

async function findLogin(code: string): Promise<DeviceStep> {
  return { kind: "decide", code, login: await api.findDeviceLogin(code) };
}

export function Device() {
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const linkedCode = params.get("code") ?? "";
  const [user, setUser] = useState<User | null>(null);
  const [loadError, setLoadError] = useState<ApiError | null>(null);
  const [attempt, setAttempt] = useState(0);
  const [step, setStep] = useState<DeviceStep>({ kind: "code" });
  const [error, setError] = useState<ApiError | null>(null);
  const [pending, setPending] = useState<DeviceViewProps["pending"]>(null);

  useEffect(() => {
    let cancelled = false;
    async function load() {
      const session = await api.session();
      if (linkedCode) {
        try {
          const linked = await findLogin(linkedCode);
          if (!cancelled) setStep(linked);
        } catch (err) {
          const refusal = toApiError(err);
          if (refusal.code !== "not_found") throw refusal;
          if (!cancelled) setError(refusal);
        }
      }
      if (!cancelled) setUser(session.user ?? null);
    }
    load().catch((err) => {
      if (cancelled) return;
      if (err instanceof ApiError && err.status === 401) navigate(logInForDevice(linkedCode), { replace: true });
      else setLoadError(toApiError(err));
    });
    return () => {
      cancelled = true;
    };
  }, [attempt, linkedCode, navigate]);

  async function run(action: NonNullable<DeviceViewProps["pending"]>, task: () => Promise<DeviceStep>) {
    if (pending) return;
    setPending(action);
    setError(null);
    try {
      setStep(await task());
    } catch (err) {
      const refusal = toApiError(err);
      if (refusal.status === 401) {
        navigate(logInForDevice(linkedCode), { replace: true });
        return;
      }
      if (refusal.code === "not_found") setStep({ kind: "code" });
      setError(refusal);
    } finally {
      setPending(null);
    }
  }

  if (loadError) {
    return (
      <AuthLayout title={t("Log in a device")}>
        <Alert
          status="error"
          title={t("Couldn't load this page")}
          action={
            <Button
              size="sm"
              onClick={() => {
                setLoadError(null);
                setAttempt((n) => n + 1);
              }}
            >
              {t("Try again")}
            </Button>
          }
        >
          {loadError.message}
        </Alert>
      </AuthLayout>
    );
  }
  if (!user) return null;
  return (
    <>
      <DeviceView
        step={step}
        email={user.email}
        error={error}
        pending={pending}
        onCode={(code) => run("continue", () => findLogin(code))}
        onApprove={() =>
          step.kind === "decide" &&
          run("approve", async () => {
            await api.approveDeviceLogin(step.code);
            return { kind: "approved" };
          })
        }
        onRefuse={() =>
          step.kind === "decide" &&
          run("refuse", async () => {
            await api.refuseDeviceLogin(step.code);
            return { kind: "refused" };
          })
        }
      />
      <ConfirmGate email={user.email} logInPath={logInForDevice(linkedCode)} />
    </>
  );
}
