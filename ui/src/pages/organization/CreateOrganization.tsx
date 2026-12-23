import { useNavigate } from "react-router";
import { api, formErrors } from "../../api";
import { Button } from "../../components/Button";
import { Card, CardFooter } from "../../components/Card";
import { Field } from "../../components/Field";
import { FormSection } from "../../components/FormSection";
import { Input } from "../../components/Input";
import { PageHeader } from "../../components/PageHeader";
import { t } from "../../lang";
import { FormAlert, useAccountForm, type FormState } from "../account/AccountPage";
import type { NameErrors } from "../account/checks";
import { useShell } from "../Shell";
import { checkOrganizationName } from "./checks";

export function CreateOrganizationView({ form = {} }: { form?: FormState<NameErrors> }) {
  const errors = formErrors(form.error, ["name"]);
  return (
    <>
      <PageHeader title={t("Create an organization")} />
      <Card className="mt-6">
        <form onSubmit={form.onSubmit} noValidate>
          <FormSection title={t("Organization")} description={t("Servers, apps and the people who run them belong to one. You'll be its owner.")}>
            <FormAlert error={errors.alert} />
            <Field label={t("Name")} error={form.errors?.name ?? errors.fields.name}>
              <Input name="name" autoComplete="organization" placeholder={t("Northwind")} className="max-w-sm" />
            </Field>
          </FormSection>
          <CardFooter>
            <Button type="submit" variant="primary" busy={form.pending} busyLabel={t("Creating organization")}>
              {t("Create organization")}
            </Button>
          </CardFooter>
        </form>
      </Card>
    </>
  );
}

export function CreateOrganization() {
  const navigate = useNavigate();
  const { reloadOrganizations } = useShell();
  const form = useAccountForm(
    (data) => checkOrganizationName(String(data.get("name") ?? "")),
    async (data) => {
      const organization = await api.createOrganization(String(data.get("name") ?? ""));
      await reloadOrganizations();
      navigate(`/${organization.id}`, { replace: true });
    },
  );
  return <CreateOrganizationView form={form} />;
}
