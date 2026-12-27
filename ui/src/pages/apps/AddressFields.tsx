import type { TemplatePort } from "../../api";
import { Field } from "../../components/Field";
import { Input } from "../../components/Input";
import { mono, MonoText } from "../../components/MonoText";
import { t } from "../../lang";
import { splitAddress } from "./addresses";
import { checkPort } from "../servers/checks";
import { domainUrl } from "./status";

export type FieldInput = { value: string; error?: string; onChange: (value: string) => void; onBlur: () => void };

export function AddressFields({ label, host, port }: { label: string; host: FieldInput; port: FieldInput }) {
  const address = splitAddress(host.value);
  const hostPort = address.port ?? port.value.trim();
  const url = address.host && !checkPort(hostPort) ? domainUrl({ name: "", host: address.host, hostPort: Number(hostPort) }) : undefined;
  return (
    <div role="group" aria-label={label} className="grid grid-cols-[minmax(0,1fr)_128px] items-start gap-4">
      <Field
        label={label}
        hint={url ? <MonoText>{t("Opens at {url}", { url: mono(url) })}</MonoText> : t("What people open: the server's IP address, or a hostname that leads to it.")}
        error={host.error}
        className="wrap-anywhere"
      >
        <Input mono value={host.value} onChange={(e) => host.onChange(e.target.value)} onBlur={host.onBlur} placeholder="203.0.113.10" autoComplete="off" autoCapitalize="off" spellCheck={false} />
      </Field>
      <Field label={t("Port")} error={port.error}>
        <Input mono inputMode="numeric" value={port.value} onChange={(e) => port.onChange(e.target.value)} onBlur={port.onBlur} autoComplete="off" />
      </Field>
    </div>
  );
}

export function PortField({ port: p, value, error, onChange, onBlur }: { port: Pick<TemplatePort, "name" | "about" | "protocol" | "fixed"> } & FieldInput) {
  const protocol = p.protocol.toUpperCase();
  return (
    <Field label={p.about ?? p.name} hint={p.fixed ? t("The app works on no other port.") : t("Reached at this port of the server.")} error={error}>
      {p.fixed ? (
        <p data-invalid={error ? true : undefined} className="flex h-8 items-center gap-2 text-ui">
          <span className="font-mono">{value}</span>
          <span className="text-muted">{protocol}</span>
        </p>
      ) : (
        <Input mono inputMode="numeric" suffix={protocol} value={value} onChange={(e) => onChange(e.target.value)} onBlur={onBlur} autoComplete="off" />
      )}
    </Field>
  );
}
