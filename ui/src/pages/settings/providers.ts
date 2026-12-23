import type { Capability, Connection, CredentialField, Provider } from "../../api.ts";
import { t } from "../../lang/index.ts";

export type FieldCopy = { label: string; hint?: string };

export type ProviderCopy = {
  about?: string;
  /** The action that puts in new credentials: "Replace token". */
  replace: string;
  replaceHelp: string;
  fields: Readonly<Record<string, FieldCopy>>;
};

// The API names providers and their fields by key and leaves the words to
// each client, so a translation of the dashboard covers them.
function copies(): Readonly<Record<string, ProviderCopy>> {
  return {
    hetzner: {
      about: t("Cloud servers, billed to your Hetzner account."),
      replace: t("Replace token"),
      replaceHelp: t("Use a token from the same project: the servers made through this connection are in it."),
      fields: {
        token: {
          label: t("API token"),
          hint: t("Make one in the Hetzner Console, in your project's Security → API tokens, with Read & Write."),
        },
      },
    },
    multipass: {
      ...fallback(),
      about: t("Runs servers as virtual machines on the machine running deploykit, for development."),
    },
  };
}

function fallback(): ProviderCopy {
  return {
    replace: t("Replace credentials"),
    replaceHelp: t("They must reach the same account: the servers made through this connection are in it."),
    fields: {},
  };
}

export function providerCopy(name: string): ProviderCopy {
  const known = copies();
  return Object.hasOwn(known, name) ? known[name] : fallback();
}

export function fieldCopy(provider: string, field: CredentialField): FieldCopy {
  const fields = providerCopy(provider).fields;
  return Object.hasOwn(fields, field.key) ? fields[field.key] : { label: field.key };
}

/** providerTitle is the provider's own name, or its key when this install no longer offers it. */
export function providerTitle(providers: readonly Provider[] | undefined, name: string) {
  return providers?.find((p) => p.name === name)?.title ?? name;
}

export function can(providers: readonly Provider[] | undefined, name: string, capability: Capability) {
  return providers?.find((p) => p.name === name)?.capabilities.includes(capability) ?? false;
}

export function serverMakers(connections: readonly Connection[] | undefined, providers: readonly Provider[] | undefined): Connection[] {
  return connections?.filter((c) => can(providers, c.provider, "servers")) ?? [];
}
