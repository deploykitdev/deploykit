import type { CredentialField, Credentials } from "../../api.ts";
import { t } from "../../lang/index.ts";
import { limits } from "../../limits.gen.ts";

// Each returns errors by the field's key in the request's JSON, as the API
// names them: "name", "credentials.token".

export type ConnectionErrors = Record<string, string | undefined>;

export function checkConnectionName(name: string): ConnectionErrors {
  if (!name.trim()) return { name: t("connection|Enter a name.") };
  // In characters, as the API counts, not UTF-16 units.
  if ([...name.trim()].length > limits.connectionNameMax) return { name: t("Use at most {max} characters.", { max: limits.connectionNameMax }) };
  return {};
}

export function checkCredentials(fields: readonly CredentialField[], credentials: Credentials): ConnectionErrors {
  const wrong: ConnectionErrors = {};
  for (const f of fields) {
    if (!credentials[f.key]?.trim()) wrong[`credentials.${f.key}`] = t("Enter a value.");
  }
  return wrong;
}
