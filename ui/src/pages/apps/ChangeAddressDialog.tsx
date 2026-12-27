import { useState } from "react";
import { formErrors, type ApiError, type App, type AppSettings } from "../../api";
import { Alert } from "../../components/Alert";
import { Dialog } from "../../components/Dialog";
import { t } from "../../lang";
import { AddressFields, PortField } from "./AddressFields";
import { addressesOf, changeablePorts, checkAddresses, domainPortKey, hostKey, portKey, splitHost, toAddresses, type Addresses, type FormValues } from "./addresses";

export type ChangeAddressDialogProps = {
  app: App;
  settings: AppSettings;
  open: boolean;
  busy?: boolean;
  error?: ApiError | null;
  onChange?: (addresses: Addresses) => void;
  onCancel?: () => void;
};

export function ChangeAddressDialog({ app, settings, open, busy, error, onChange, onCancel }: ChangeAddressDialogProps) {
  const [typed, setTyped] = useState<FormValues>({});
  const [checkedKeys, setCheckedKeys] = useState<string[]>([]);
  const [sent, setSent] = useState<FormValues>();

  const { template } = settings;
  const fields = { domains: app.domains, ports: changeablePorts(app, settings) };
  const before = addressesOf(fields);
  const values = { ...before, ...typed };
  const keys = Object.keys(before);
  const found = checkAddresses(fields, values);
  const refused = formErrors(sent && error, keys);

  function change(changed: FormValues) {
    setTyped({ ...typed, ...changed });
    setCheckedKeys(checkedKeys.filter((key) => !(key in changed)));
  }

  function submit() {
    const split: FormValues = Object.assign({}, ...app.domains.map((d) => splitHost(d, values)));
    const final = { ...values, ...split };
    setTyped({ ...typed, ...split });
    setCheckedKeys(keys);
    if (Object.keys(checkAddresses(fields, final)).length > 0) return;
    setSent(final);
    onChange?.(toAddresses(fields, final));
  }

  const input = (key: string) => ({
    value: values[key],
    onChange: (value: string) => change({ [key]: value }),
    onBlur: () => setCheckedKeys([...checkedKeys, key]),
    error: (checkedKeys.includes(key) ? found[key] : undefined) ?? (sent?.[key] === values[key] ? refused.fields[key] : undefined),
  });
  const about = (name: string) => template.domains.find((d) => d.name === name)?.about ?? name;

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => !next && onCancel?.()}
      title={t("Change the address of {name}", { name: app.name })}
      description={app.want === "stopped" ? t("It is stopped now, and starts at the new address. Its data is kept.") : t("It restarts at the new address, and the old one stops working. Its data is kept.")}
      actionLabel={app.want === "stopped" ? t("Change and start") : t("Change address")}
      onAction={submit}
      actionDisabled={keys.every((key) => values[key] === before[key])}
      busy={busy}
    >
      {refused.alert && (
        <Alert status="error" title={t("Couldn't change the address")}>
          {refused.alert.message}
        </Alert>
      )}
      {app.domains.map((d) => (
        <AddressFields
          key={d.name}
          label={app.domains.length === 1 ? t("Address") : about(d.name)}
          host={{
            ...input(hostKey(d)),
            onBlur: () => {
              const split = splitHost(d, values);
              setTyped({ ...typed, ...split });
              setCheckedKeys([...checkedKeys, hostKey(d)]);
            },
          }}
          port={input(domainPortKey(d))}
        />
      ))}
      {fields.ports.map((p) => (
        <PortField key={p.name} port={{ ...p, about: template.ports.find((x) => x.name === p.name)?.about }} {...input(portKey(p))} />
      ))}
    </Dialog>
  );
}
