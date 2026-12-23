import { useEffect, useState, type FormEvent } from "react";
import { Link as RouterLink, useNavigate } from "react-router";
import { api, ApiError, formErrors, type SignupState } from "../api";
import { Alert } from "../components/Alert";
import { AuthForm, AuthLayout } from "../components/AuthLayout";
import { buttonClass } from "../components/Button";
import { cx } from "../components/cx";
import { Field } from "../components/Field";
import { Input } from "../components/Input";
import { Link } from "../components/Link";
import { PasswordInput } from "../components/PasswordInput";
import { t } from "../lang";
import { limits } from "../limits.gen";

// passwordHint is the password's hint, and the error for one too short, so
// the browser can say so before the API does in its own words.
function passwordHint() {
  return t("At least {min, plural, one {# character} other {# characters}}.", { min: limits.passwordMin });
}

export type RegisterErrors = { name?: string; email?: string; password?: string };

export type RegisterViewProps = {
  state: SignupState;
  error?: ApiError | null;
  errors?: RegisterErrors;
  pending?: boolean;
  onSubmit?: (event: FormEvent<HTMLFormElement>) => void;
};

export function RegisterView({ state, error, errors = {}, pending, onSubmit }: RegisterViewProps) {
  if (!state.open) {
    return (
      <AuthLayout title={t("Registration is closed")} subtitle={t("Ask the person who runs this deploykit for an account.")}>
        <RouterLink to="/login" className={cx(buttonClass({ size: "xl" }), "w-full")}>
          {t("Log in")}
        </RouterLink>
      </AuthLayout>
    );
  }
  const { fields, alert } = formErrors(error, ["name", "email", "password"]);
  const taken = error?.fields.email?.some((e) => e.code === "taken") ?? false;
  return (
    <AuthLayout
      title={state.firstUser ? t("Welcome to deploykit") : t("Create your account")}
      documentTitle={t("Create account")}
      subtitle={state.firstUser ? t("Create the account that owns this install.") : undefined}
    >
      <AuthForm
        error={alert}
        action={t("Create account")}
        busyAction={t("Creating account")}
        pending={pending}
        onSubmit={onSubmit}
        note={
          // One sentence in two messages, since a message can't hold the link.
          !state.firstUser && (
            <>
              {t("Have an account?")} <Link to="/login">{t("Log in")}</Link>
            </>
          )
        }
      >
        <Field label={t("Name")} size="lg" error={errors.name ?? fields.name}>
          <Input size="lg" name="name" autoComplete="name" autoFocus />
        </Field>
        <Field
          label={t("Email")}
          size="lg"
          error={
            errors.email ??
            (taken ? (
              <>
                {fields.email}{" "}
                <Link to="/login" className="underline underline-offset-2">
                  {t("Log in instead")}
                </Link>
              </>
            ) : (
              fields.email
            ))
          }
        >
          <Input size="lg" name="email" type="email" autoComplete="email" placeholder={t("you@company.com")} />
        </Field>
        <Field label={t("Password")} size="lg" hint={passwordHint()} error={errors.password ?? fields.password}>
          <PasswordInput size="lg" name="password" autoComplete="new-password" />
        </Field>
      </AuthForm>
    </AuthLayout>
  );
}

export function Register() {
  const navigate = useNavigate();
  const [state, setState] = useState<SignupState | null>(null);
  const [error, setError] = useState<ApiError | null>(null);
  const [errors, setErrors] = useState<RegisterErrors>({});
  const [pending, setPending] = useState(false);

  useEffect(() => {
    let cancelled = false;
    api
      .signupState()
      .then((s) => !cancelled && setState(s))
      .catch((err) => !cancelled && setError(err instanceof ApiError ? err : new ApiError(0, t("Something went wrong."))));
    return () => {
      cancelled = true;
    };
  }, []);

  async function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (pending) return;
    const form = new FormData(event.currentTarget);
    const name = String(form.get("name")).trim();
    const email = String(form.get("email")).trim();
    const password = String(form.get("password"));
    const wrong: RegisterErrors = {};
    if (!name) wrong.name = t("Enter your name.");
    if (!email) wrong.email = t("Enter your email address.");
    if (!password) wrong.password = t("Enter a password.");
    else if ([...password].length < limits.passwordMin) wrong.password = passwordHint();
    setErrors(wrong);
    setError(null);
    if (wrong.name || wrong.email || wrong.password) return;
    setPending(true);
    try {
      await api.signUp(name, email, password);
      navigate("/", { replace: true });
    } catch (err) {
      setError(err instanceof ApiError ? err : new ApiError(0, t("Something went wrong. Try again.")));
      if (err instanceof ApiError && err.status === 403) {
        setState({ open: false, firstUser: false });
      }
    } finally {
      setPending(false);
    }
  }

  if (!state) {
    return error ? (
      <AuthLayout title={t("Create your account")}>
        <Alert status="error" title={error.message} />
      </AuthLayout>
    ) : null;
  }
  return <RegisterView state={state} error={error} errors={errors} pending={pending} onSubmit={onSubmit} />;
}
