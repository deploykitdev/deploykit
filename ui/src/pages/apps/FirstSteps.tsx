import type { AppStep } from "../../api";
import { buttonClass } from "../../components/Button";
import { Card, CardHeader } from "../../components/Card";
import { CopyButton } from "../../components/CopyField";
import { Field } from "../../components/Field";
import { ExternalIcon } from "../../components/icons";
import { PasswordInput } from "../../components/PasswordInput";
import { useToast } from "../../components/Toast";
import { t } from "../../lang";

export function FirstSteps({ steps, serving = false, canOpen = false }: { steps: AppStep[]; serving?: boolean; canOpen?: boolean }) {
  if (steps.length === 0) return null;
  return (
    <Card className={serving ? "max-lg:order-first" : undefined}>
      <CardHeader title={serving ? t("First steps") : t("Once it's running")} />
      <ol className="flex flex-col gap-5 px-4 py-5 text-ui sm:px-5">
        {steps.map((step, i) => (
          <li key={i} className="flex gap-2">
            {steps.length > 1 && <span className="w-4 shrink-0 text-muted tabular-nums">{i + 1}</span>}
            <div className="min-w-0 flex-1">
              <p className="font-medium">{step.title}</p>
              {step.text && <p className="mt-0.5 text-muted">{step.text}</p>}
              {serving && step.show?.map((secret) => <Secret key={secret.name} {...secret} />)}
              {canOpen && step.open && (
                <a href={step.open} target="_blank" rel="noreferrer" aria-label={t("Open {address}", { address: step.open })} className={`${buttonClass({ size: "sm" })} mt-3`}>
                  {t("Open")}
                  <ExternalIcon aria-hidden />
                </a>
              )}
            </div>
          </li>
        ))}
      </ol>
    </Card>
  );
}

function Secret({ name, value }: { name: string; value: string }) {
  const toast = useToast();
  return (
    <Field label={<span className="font-mono text-xs font-normal text-muted">{name}</span>} className="mt-3">
      <div className="flex items-center gap-1">
        <PasswordInput mono readOnly value={value} showLabel={t("Show value")} hideLabel={t("Hide value")} autoComplete="off" className="min-w-0 flex-1" />
        <CopyButton
          value={value}
          label={t("Copy {name}", { name })}
          onFail={() => toast.add({ type: "error", title: t("Couldn't copy it"), description: t("Show the value, then select and copy it yourself.") })}
        />
      </div>
    </Field>
  );
}
