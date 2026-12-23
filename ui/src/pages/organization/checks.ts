import { t } from "../../lang/index.ts";
import type { NameErrors } from "../account/checks.ts";

export function checkOrganizationName(name: string): NameErrors {
  return name.trim() ? {} : { name: t("Enter a name.") };
}
