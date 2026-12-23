import { useEffect, useState, type FormEvent } from "react";
import { useNavigate, useSearchParams } from "react-router";
import { api, ApiError } from "../api";
import { AuthForm, AuthLayout } from "../components/AuthLayout";
import { Field } from "../components/Field";
import { Input } from "../components/Input";
import { Link } from "../components/Link";
import { PasswordInput } from "../components/PasswordInput";
import { t } from "../lang";
import { afterLogIn } from "./afterLogIn";

export type LogInErrors = { email?: string; password?: string };

export type LogInViewProps = {
  error?: ApiError | null;
  errors?: LogInErrors;
  pending?: boolean;
  signupOpen?: boolean;
  onSubmit?: (event: FormEvent<HTMLFormElement>) => void;
};

export function LogInView({ error, errors = {}, pending, signupOpen, onSubmit }: LogInViewProps) {
  // Wrong credentials go under Email, the first field to check. The message
  // names both fields, so it never says which one was wrong. Other refusals,
  // such as being rate limited, belong to no field.
  const wrong = error?.status === 401;
  return (
    <AuthLayout title={t("Log in to deploykit")} documentTitle={t("Log in")}>
      <AuthForm
        error={wrong ? null : error}
        action={t("Log in")}
        busyAction={t("Logging in")}
        pending={pending}
        onSubmit={onSubmit}
        note={
          // One sentence in two messages, since a message can't hold the link.
          signupOpen && (
            <>
              {t("New here?")} <Link to="/register">{t("Create an account")}</Link>
            </>
          )
        }
      >
        <Field label={t("Email")} size="lg" error={errors.email ?? (wrong ? error.message : undefined)}>
          <Input size="lg" name="email" type="email" autoComplete="username" autoFocus placeholder={t("you@company.com")} />
        </Field>
        <Field label={t("Password")} size="lg" error={errors.password}>
          <PasswordInput size="lg" name="password" autoComplete="current-password" />
        </Field>
      </AuthForm>
    </AuthLayout>
  );
}

export function LogIn() {
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const next = afterLogIn(params);
  const [error, setError] = useState<ApiError | null>(null);
  const [errors, setErrors] = useState<LogInErrors>({});
  const [pending, setPending] = useState(false);
  const [signupOpen, setSignupOpen] = useState(false);

  useEffect(() => {
    let cancelled = false;
    api
      .session()
      .then(() => !cancelled && navigate(next, { replace: true }))
      .catch(() => {});
    api
      .signupState()
      .then((state) => {
        if (cancelled) return;
        if (state.firstUser) {
          navigate("/register", { replace: true });
          return;
        }
        setSignupOpen(state.open);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [navigate, next]);

  async function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (pending) return;
    const formElement = event.currentTarget;
    const form = new FormData(formElement);
    const email = String(form.get("email")).trim();
    const password = String(form.get("password"));
    const missing: LogInErrors = {};
    if (!email) missing.email = t("Enter your email address.");
    if (!password) missing.password = t("Enter your password.");
    setErrors(missing);
    setError(null);
    if (missing.email || missing.password) return;
    setPending(true);
    try {
      await api.logIn(email, password);
      navigate(next, { replace: true });
    } catch (err) {
      setError(err instanceof ApiError ? err : new ApiError(0, t("Something went wrong. Try again.")));
      // After wrong credentials the password is the likelier mistake: clear
      // it and put the cursor there, keeping the email as typed.
      if (err instanceof ApiError && err.status === 401) {
        const field = formElement.elements.namedItem("password");
        if (field instanceof HTMLInputElement) {
          field.value = "";
          field.focus();
        }
      }
    } finally {
      setPending(false);
    }
  }

  return <LogInView error={error} errors={errors} pending={pending} signupOpen={signupOpen} onSubmit={onSubmit} />;
}
