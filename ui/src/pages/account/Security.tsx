import { api, formErrors, type User } from "../../api";
import { Button } from "../../components/Button";
import { Card, CardFooter } from "../../components/Card";
import { Field } from "../../components/Field";
import { FormSection } from "../../components/FormSection";
import { PasswordInput } from "../../components/PasswordInput";
import { useToast } from "../../components/Toast";
import { t } from "../../lang";
import { useShell } from "../Shell";
import { AccountPage, FormAlert, setValue, useAccountForm, type FormState } from "./AccountPage";
import { checkPassword, passwordHint, type PasswordErrors } from "./checks";

export type SecurityViewProps = {
  user: User;
  password?: FormState<PasswordErrors>;
};

export function SecurityView({ user, password = {} }: SecurityViewProps) {
  const { fields, alert } = formErrors(password.error, ["password"]);
  return (
    <AccountPage section="security">
      <Card>
        <form onSubmit={password.onSubmit} noValidate>
          <FormSection title={t("Password")} description={t("Use one you don't use anywhere else; a password manager can make one.")}>
            {/* For password managers, which file the new password under this address. */}
            <input type="email" autoComplete="username" value={user.email} readOnly hidden />
            <FormAlert error={alert} />
            <Field label={t("New password")} hint={passwordHint()} error={password.errors?.password ?? fields.password}>
              <PasswordInput name="password" autoComplete="new-password" className="max-w-sm" />
            </Field>
          </FormSection>
          <CardFooter note={t("Logs you out on your other devices.")}>
            <Button type="submit" variant="primary" busy={password.pending} busyLabel={t("Changing password")}>
              {t("Change password")}
            </Button>
          </CardFooter>
        </form>
      </Card>
    </AccountPage>
  );
}

export function Security() {
  const { user } = useShell();
  const toast = useToast();

  const password = useAccountForm(
    (form) => checkPassword(String(form.get("password"))),
    async (form, element) => {
      await api.changePassword(String(form.get("password")));
      setValue(element, "password", "");
      toast.add({ title: t("Password changed"), description: t("Your other devices are logged out.") });
    },
  );

  return <SecurityView user={user} password={password} />;
}
