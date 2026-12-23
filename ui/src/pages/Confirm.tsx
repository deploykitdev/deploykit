import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router";
import { api, ApiError, formErrors, setConfirmer, toApiError } from "../api";
import { Dialog } from "../components/Dialog";
import { Field } from "../components/Field";
import { PasswordInput } from "../components/PasswordInput";
import { t } from "../lang";
import { limits } from "../limits.gen";
import { FormAlert } from "./account/AccountPage";
import { checkConfirm, type PasswordErrors } from "./account/checks";

export type ConfirmDialogProps = {
  open: boolean;
  email: string;
  password?: string;
  errors?: PasswordErrors;
  busy?: boolean;
  error?: ApiError | null;
  onConfirm?: (password: string) => void;
  onCancel?: () => void;
};

export function ConfirmDialog({ open, email, password: initial = "", errors = {}, busy, error, onConfirm, onCancel }: ConfirmDialogProps) {
  const [password, setPassword] = useState(initial);
  const [wrong, setWrong] = useState<PasswordErrors>(errors);
  const shown = formErrors(error, ["password"]);

  function submit() {
    const found = checkConfirm(password);
    setWrong(found);
    if (!found.password) onConfirm?.(password);
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => !o && onCancel?.()}
      title={t("Confirm it's you")}
      description={t("Enter your password to continue. You won't be asked again for {n, plural, one {# minute} other {# minutes}}.", { n: limits.sessionConfirmMinutes })}
      actionLabel={t("Confirm")}
      busy={busy}
      onAction={submit}
    >
      <FormAlert error={shown.alert} />
      {/* For password managers, which file the password under this address. */}
      <input type="email" autoComplete="username" value={email} readOnly hidden />
      <Field label={t("Password")} error={wrong.password ?? shown.fields.password}>
        <PasswordInput name="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" />
      </Field>
    </Dialog>
  );
}

export function ConfirmGate({ email, logInPath = "/login" }: { email: string; logInPath?: string }) {
  const navigate = useNavigate();
  const [answer, setAnswer] = useState<((confirmed: boolean) => void) | null>(null);
  const pending = useRef<((confirmed: boolean) => void) | null>(null);
  const [asked, setAsked] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);

  useEffect(() => {
    const unset = setConfirmer(
      () =>
        new Promise<boolean>((resolve) => {
          setError(null);
          setAsked((n) => n + 1);
          pending.current = resolve;
          setAnswer(() => resolve);
        }),
    );
    return () => {
      unset();
      // Leaving the shell while it asks, as on a 401, refuses the request
      // waiting on it, so the next ask isn't handed this one's answer.
      pending.current?.(false);
    };
  }, []);

  function finish(confirmed: boolean) {
    answer?.(confirmed);
    pending.current = null;
    setAnswer(null);
  }

  async function confirm(password: string) {
    if (busy) return;
    setBusy(true);
    setError(null);
    try {
      await api.confirm(password);
      finish(true);
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        finish(false);
        navigate(logInPath, { replace: true });
        return;
      }
      setError(toApiError(err));
    } finally {
      setBusy(false);
    }
  }

  return <ConfirmDialog key={asked} open={answer !== null} email={email} busy={busy} error={error} onConfirm={confirm} onCancel={() => !busy && finish(false)} />;
}
