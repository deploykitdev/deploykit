import { api, formErrors, type MemberOrganization } from "../../api";
import { Button } from "../../components/Button";
import { Card, CardFooter } from "../../components/Card";
import { CopyField } from "../../components/CopyField";
import { Field } from "../../components/Field";
import { FormSection } from "../../components/FormSection";
import { Input } from "../../components/Input";
import { Time } from "../../components/Time";
import { useToast } from "../../components/Toast";
import { t } from "../../lang";
import { FormAlert, setValue, useAccountForm, type FormState } from "../account/AccountPage";
import type { NameErrors } from "../account/checks";
import { checkOrganizationName } from "../organization/checks";
import { useOrganization } from "../organization/OrganizationLayout";
import { canChangeOrganization } from "../organization/roles";
import { SettingsPage } from "./SettingsPage";

export function GeneralView({ organization, form = {} }: { organization: MemberOrganization; form?: FormState<NameErrors> }) {
  const errors = formErrors(form.error, ["name"]);
  const editable = canChangeOrganization(organization.role);
  return (
    <SettingsPage
      section="general"
      facts={[
        organization.type === "personal" ? t("Personal organization") : t("Shared organization"),
        <>
          {t("Created")} <Time date={new Date(organization.createdAt)} />
        </>,
      ]}
    >
      <Card>
        <form onSubmit={form.onSubmit} noValidate>
          <FormSection title={t("Organization")} description={t("How the organization appears to its members.")}>
            <FormAlert error={errors.alert} />
            <Field
              label={t("Name")}
              hint={editable ? undefined : t("Only owners and admins can change it.")}
              error={form.errors?.name ?? errors.fields.name}
            >
              <Input name="name" defaultValue={organization.name} autoComplete="organization" disabled={!editable} className="max-w-sm" />
            </Field>
            <Field label={t("Organization ID")} hint={t("For the API and when you write to support.")}>
              <CopyField value={organization.id} copyLabel={t("Copy organization ID")} className="max-w-sm" />
            </Field>
          </FormSection>
          {editable && (
            <CardFooter note={t("Every member sees the change at once.")}>
              <Button type="submit" variant="primary" busy={form.pending} busyLabel={t("Saving")}>
                {t("Save")}
              </Button>
            </CardFooter>
          )}
        </form>
      </Card>
    </SettingsPage>
  );
}

export function General() {
  const { organization, setOrganization } = useOrganization();
  const toast = useToast();
  const form = useAccountForm(
    (data) => checkOrganizationName(String(data.get("name") ?? "")),
    async (data, element) => {
      const updated = await api.updateOrganization(organization.id, String(data.get("name") ?? ""));
      setOrganization(updated);
      setValue(element, "name", updated.name);
      toast.add({ title: t("Organization saved") });
    },
  );
  return <GeneralView organization={organization} form={form} />;
}
