import { useRef, useState, type FormEvent, type ReactNode } from "react";
import { Button } from "../components/Button";
import { Card, CardBody, CardFooter, CardHeader } from "../components/Card";
import { Checkbox } from "../components/Checkbox";
import { CopyButton, CopyField } from "../components/CopyField";
import { Disclosure } from "../components/Disclosure";
import { Field } from "../components/Field";
import { BranchIcon, SearchIcon, ServerIcon, SSHKeyIcon } from "../components/icons";
import { Input } from "../components/Input";
import { Radio, RadioGroup } from "../components/RadioGroup";
import { Select, type SelectOption } from "../components/Select";
import { StatusLabel } from "../components/StatusLabel";
import { Switch, SwitchControl } from "../components/Switch";
import { Textarea } from "../components/Textarea";
import { Token } from "../components/Token";
import { Section, Specimen } from "./Specimen";

const regions: SelectOption[] = [
  { value: "fsn1", label: "Falkenstein" },
  { value: "nbg1", label: "Nuremberg" },
  { value: "hel1", label: "Helsinki" },
  { value: "ash", label: "Ashburn", disabled: true },
];

const sorts: SelectOption[] = [
  { value: "newest", label: "Newest" },
  { value: "oldest", label: "Oldest" },
  { value: "name", label: "Name" },
];

const serverTypes: SelectOption[] = [
  { value: "cx22", label: "CX22 · 2 vCPU · 4 GB" },
  { value: "cx32", label: "CX32 · 4 vCPU · 8 GB" },
  { value: "cx42", label: "CX42 · 8 vCPU · 16 GB" },
];

const hook = "https://deploykit.example.com/api/hooks/dkh_7f3k2m9x4q8w1z6v";

export default function FormsPage() {
  const popup = useRef<HTMLDivElement>(null);
  const [keys, setKeys] = useState(["jorge@macbook", "ci@github-actions", "marta@thinkpad"]);
  return (
    <>
      <Section title="Field" description="Label above, always visible; then one 12px line: the hint, or the error in its place.">
        <Specimen name="With a hint" caption="says what the value is for">
          <Field label="Server name" hint="Used as the hostname and in the dashboard." className="w-80">
            <Input mono placeholder="fra-web-2" />
          </Field>
        </Specimen>
        <Specimen name="With an error" caption="says how to fix it, in place of the hint">
          <Field label="Server name" hint="Used as the hostname and in the dashboard." error="Use lowercase letters, numbers and dashes." className="w-80">
            <Input mono defaultValue="Fra Web 2" />
          </Field>
        </Specimen>
        <Specimen name="Optional" caption="required fields carry no mark">
          <Field label="Description" optional className="w-80">
            <Input placeholder="Runs the marketing site" />
          </Field>
        </Specimen>
      </Section>

      <Section title="Input" description="One box, 32px, the height of a medium button.">
        <Specimen name="Placeholder" caption="an example, never the label">
          <Input aria-label="Domain" placeholder="example.com" className="w-60" />
        </Specimen>
        <Specimen name="Filled">
          <Input aria-label="Domain" defaultValue="shop.example.com" className="w-60" />
        </Specimen>
        <Specimen name="Hover" caption="border --check, no fill">
          <Input aria-label="Domain" placeholder="example.com" forceState="hover" className="w-60" />
        </Specimen>
        <Specimen name="Focus" caption="its own border plus a 1px ring">
          <Input aria-label="Domain" defaultValue="shop.example.com" forceState="focus" className="w-60" />
        </Specimen>
        <Specimen name="Error" caption="the border turns red">
          <Input aria-label="Domain" defaultValue="shop example" invalid className="w-60" />
        </Specimen>
        <Specimen name="Error, focused" caption="stays red while it is fixed">
          <Input aria-label="Domain" defaultValue="shop example" invalid forceState="focus" className="w-60" />
        </Specimen>
        <Specimen name="Disabled" caption="fills --inset, no shadow">
          <Input aria-label="Domain" defaultValue="shop.example.com" disabled className="w-60" />
        </Specimen>
        <Specimen name="Disabled, empty">
          <Input aria-label="Domain" placeholder="example.com" disabled className="w-60" />
        </Specimen>
      </Section>

      <Section title="Input variations" description="Variations on one box.">
        <Specimen name="Fixed prefix" caption="on the page colour">
          <Input aria-label="Health check URL" prefix="https://" placeholder="example.com/health" className="w-72" />
        </Specimen>
        <Specimen name="Leading icon" caption="in --muted">
          <Input aria-label="Search servers" icon={SearchIcon} placeholder="Search servers" className="w-72" />
        </Specimen>
        <Specimen name="Unit suffix" caption="in --muted">
          <Input aria-label="Volume size" inputMode="numeric" defaultValue="80" suffix="GB" className="w-40" />
        </Specimen>
        <Specimen name="Mono" caption="machine values: hosts, names, paths">
          <Input aria-label="Path" mono defaultValue="/var/www/shop" className="w-60" />
        </Specimen>
        <Specimen name="Prefix, focused">
          <Input aria-label="Health check URL" prefix="https://" defaultValue="shop.example.com/health" forceState="focus" className="w-72" />
        </Specimen>
        <Specimen name="Prefix, disabled">
          <Input aria-label="Health check URL" prefix="https://" defaultValue="shop.example.com/health" disabled className="w-72" />
        </Specimen>
      </Section>

      <Section title="Select" description="The same box with a 16px chevron. Open, its list sits at e2 4px below, the chosen option ticked.">
        <Specimen name="Placeholder">
          <div className="w-60">
            <Select aria-label="Region" options={regions} placeholder="Choose a region" />
          </div>
        </Specimen>
        <Specimen name="Chosen">
          <div className="w-60">
            <Select aria-label="Region" options={regions} defaultValue="fsn1" />
          </div>
        </Specimen>
        <Specimen name="Hover">
          <div className="w-60">
            <Select aria-label="Region" options={regions} defaultValue="fsn1" forceState="hover" />
          </div>
        </Specimen>
        <Specimen name="Focus">
          <div className="w-60">
            <Select aria-label="Region" options={regions} defaultValue="fsn1" forceState="focus" />
          </div>
        </Specimen>
        <Specimen name="Error">
          <div className="w-60">
            <Select aria-label="Region" options={regions} placeholder="Choose a region" invalid />
          </div>
        </Specimen>
        <Specimen name="Disabled">
          <div className="w-60">
            <Select aria-label="Region" options={regions} defaultValue="fsn1" disabled />
          </div>
        </Specimen>
        <Specimen name="Open" caption="32px options; --float-hover only on the highlighted one; a disabled option in --subtle">
          <div ref={popup} className="relative h-[172px] w-60">
            <Select aria-label="Region" options={regions} defaultValue="fsn1" open container={popup} />
          </div>
        </Specimen>
        <Specimen name="Muted prefix" caption="stands in for a label, in a filter bar">
          <Select prefix="Sort by" options={sorts} defaultValue="newest" />
        </Specimen>
      </Section>

      <Section title="Textarea" description="The same box for longer text; mono for code-like input.">
        <Specimen name="Placeholder">
          <div className="w-80">
            <Textarea aria-label="Notes" placeholder="Why this server exists, who to ask" />
          </div>
        </Specimen>
        <Specimen name="Mono" caption="environment variables, keys, scripts">
          <div className="w-80">
            <Textarea aria-label="Environment variables" mono rows={4} defaultValue={"DATABASE_URL=postgres://shop@10.0.0.4/shop\nREDIS_URL=redis://10.0.0.5:6379\nAPP_ENV=production"} />
          </div>
        </Specimen>
        <Specimen name="Focus">
          <div className="w-80">
            <Textarea aria-label="Notes" defaultValue="Runs the shop and its queue workers." forceState="focus" />
          </div>
        </Specimen>
        <Specimen name="In a field, with an error">
          <Field label="Public key" error="Paste the whole key, starting with ssh-ed25519 or ssh-rsa." className="w-80">
            <Textarea mono rows={3} defaultValue="AAAAC3NzaC1lZDI1NTE5AAAAIGq" />
          </Field>
        </Specimen>
        <Specimen name="Disabled">
          <div className="w-80">
            <Textarea aria-label="Notes" defaultValue="Runs the shop and its queue workers." disabled rows={2} />
          </div>
        </Specimen>
      </Section>

      <Section title="Disclosure" description="Settings most people leave alone, folded under a label with a chevron. Its fields sit at the form's left edge.">
        <Specimen name="Closed">
          <Disclosure label="Advanced" className="w-80">
            <Field label="SSH port">
              <Input mono defaultValue="22" className="w-28" />
            </Field>
          </Disclosure>
        </Specimen>
        <Specimen name="Open">
          <Disclosure label="Advanced" defaultOpen className="w-80">
            <Checkbox label="Connect over SSH" hint="deploykit reaches the agent through the server's SSH daemon." defaultChecked />
            <Field label="SSH port">
              <Input mono defaultValue="22" className="w-28" />
            </Field>
          </Disclosure>
        </Specimen>
      </Section>

      <Section title="CopyField" description="Mono 12 with the copy button inside, filling its column. After a copy, for 2 seconds: a check, a tooltip and an announcement.">
        <Specimen name="In a field" wide>
          <Field label="Deploy hook" hint="POST to this URL to deploy the latest commit on main." className="w-[440px]">
            <CopyField value={hook} copyLabel="Copy deploy hook" />
          </Field>
        </Specimen>
        <Specimen name="Copied" caption="a check in --success and a Copied tooltip, for 2 seconds">
          <div className="w-[440px] pt-8">
            <CopyField aria-label="Deploy hook" value={hook} copyLabel="Copy deploy hook" forceCopied />
          </div>
        </Specimen>
        <Specimen name="CopyButton" caption="the inline copy button tables use">
          <div className="flex h-8 items-center gap-1">
            <span className="font-mono text-xs text-muted">srv_01m9v8b92xe71atb8rm422yxhq</span>
            <CopyButton value="srv_01m9v8b92xe71atb8rm422yxhq" label="Copy server ID" />
          </div>
        </Specimen>
        <Specimen name="CopyButton, copied">
          <div className="flex h-8 items-center gap-1 pt-0">
            <span className="font-mono text-xs text-muted">10.0.0.4</span>
            <CopyButton value="10.0.0.4" label="Copy IP address" forceCopied />
          </div>
        </Specimen>
      </Section>

      <Section title="Token" description="24px, 4px radius, a --line border; 6px apart.">
        <Specimen name="Plain">
          <Token>production</Token>
        </Specimen>
        <Specimen name="With an icon" caption="14px, --muted">
          <Token icon={BranchIcon} mono>
            main
          </Token>
        </Specimen>
        <Specimen name="Removable" caption="a 20px button named by what it removes">
          <Token icon={ServerIcon} mono onRemove={() => {}}>
            fra-web-1
          </Token>
        </Specimen>
        <Specimen name="A set" caption="6px apart; remove one to try it">
          <div className="flex max-w-[400px] flex-wrap gap-1.5">
            {keys.map((k) => (
              <Token key={k} icon={SSHKeyIcon} mono onRemove={() => setKeys(keys.filter((x) => x !== k))} removeLabel={`Remove SSH key ${k}`}>
                {k}
              </Token>
            ))}
          </div>
        </Specimen>
      </Section>

      <Section title="Checkbox" description="Independent options. Unchecked borders use --check.">
        <Specimen name="Unchecked">
          <Checkbox label="Enable backups" />
        </Specimen>
        <Specimen name="Checked">
          <Checkbox label="Enable backups" defaultChecked />
        </Specimen>
        <Specimen name="With a hint">
          <Checkbox label="Enable backups" hint="Daily snapshots, kept for 7 days." defaultChecked className="max-w-64" />
        </Specimen>
        <Specimen name="Focus" caption="the 2px ring, 2px outside">
          <Checkbox label="Enable backups" forceFocus />
        </Specimen>
        <Specimen name="Disabled" caption="the control fades, the label turns --subtle, the reason keeps --muted">
          <div className="flex flex-col gap-3">
            <Checkbox label="Enable IPv6" hint="Not offered in Ashburn yet." disabled className="max-w-64" />
            <Checkbox label="Enable backups" defaultChecked disabled />
          </div>
        </Specimen>
      </Section>

      <Section title="RadioGroup" description="One of a few, every option in view.">
        <Specimen name="With hints">
          <RadioGroup label="Deploy strategy" defaultValue="rolling" className="max-w-72">
            <Radio value="rolling" label="Rolling" hint="Starts the new release beside the old one, then switches." />
            <Radio value="recreate" label="Recreate" hint="Stops the old release first. Visitors see errors for a few seconds." />
            <Radio value="bluegreen" label="Blue-green" hint="Needs a load balancer, which this site does not have." disabled />
          </RadioGroup>
        </Specimen>
        <Specimen name="Plain">
          <RadioGroup label="Node version" defaultValue="22">
            <Radio value="20" label="20" />
            <Radio value="22" label="22" />
            <Radio value="24" label="24" />
          </RadioGroup>
        </Specimen>
        <Specimen name="Focus" caption="round ring">
          <RadioGroup label="Node version" defaultValue="22">
            <Radio value="22" label="22" forceFocus />
            <Radio value="24" label="24" />
          </RadioGroup>
        </Specimen>
        <Specimen name="Disabled, chosen">
          <RadioGroup label="Node version" defaultValue="22" disabled>
            <Radio value="22" label="22" />
            <Radio value="24" label="24" />
          </RadioGroup>
        </Specimen>
      </Section>

      <Section title="Switch" description="A setting that applies at once. The unchecked track uses --check.">
        <Specimen name="Off">
          <Switch label="Live tail" />
        </Specimen>
        <Specimen name="On">
          <Switch label="Live tail" defaultChecked />
        </Specimen>
        <Specimen name="With a hint">
          <Switch label="Deploy on push" hint="Deploys every push to main." defaultChecked className="max-w-64" />
        </Specimen>
        <Specimen name="Focus" caption="round ring">
          <Switch label="Live tail" forceFocus />
        </Specimen>
        <Specimen name="Disabled">
          <div className="flex flex-col gap-3">
            <Switch label="Deploy on push" hint="Connect a repository first." disabled className="max-w-64" />
            <Switch label="Live tail" defaultChecked disabled />
          </div>
        </Specimen>
        <Specimen name="At the end of a row" caption="after the state it is still getting to, if any">
          <Card className="w-[400px]">
            <div className="flex min-h-14 items-center gap-3 px-5 py-2.5">
              <div className="min-w-0 flex-1">
                <p id="row-switch" className="text-ui font-medium">
                  Automatic security updates
                </p>
                <p className="mt-0.5 text-xs text-muted">The server installs them on its own, every day.</p>
              </div>
              <StatusLabel kind="running">Turning on</StatusLabel>
              <SwitchControl aria-labelledby="row-switch" defaultChecked />
            </div>
          </Card>
        </Specimen>
      </Section>

      <Section title="Field with a button" description="Both 32px, 8px apart. A labelled button never sits inside the box.">
        <Specimen name="Input and button" wide>
          <Field label="Domain" hint="Point its DNS at 49.12.4.101 first." className="w-[440px]">
            <div className="flex gap-2">
              <Input placeholder="shop.example.com" mono className="flex-1" />
              <Button>Add domain</Button>
            </div>
          </Field>
        </Specimen>
      </Section>

      <Section title="Composed form" description="Two columns for short related fields. Actions in the footer, primary last, with what the action costs. Validated on blur; errors on submit.">
        <Specimen name="Add a server" caption="try it: submit it empty, or type a name and leave the field" wide>
          <AddServerForm />
        </Specimen>
        <Specimen name="After submit, with errors" caption="what was typed stays; each error replaces its hint" wide>
          <AddServerForm initialName="Fra-Web-2" submitted />
        </Specimen>
      </Section>
    </>
  );
}

const namePattern = /^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/;

function nameError(name: string): ReactNode {
  if (!name)
    return (
      <>
        Enter a name, such as <span className="font-mono">fra-web-2</span>.
      </>
    );
  if (!namePattern.test(name)) return "Use lowercase letters, numbers and dashes.";
  return undefined;
}

function AddServerForm({ initialName = "", submitted }: { initialName?: string; submitted?: boolean }) {
  const [name, setName] = useState(initialName);
  const [region, setRegion] = useState<string | null>(null);
  const [errors, setErrors] = useState<{ name?: ReactNode; region?: ReactNode }>(() =>
    submitted ? { name: nameError(initialName), region: "Choose where the server runs." } : {},
  );

  function submit(e: FormEvent) {
    e.preventDefault();
    setErrors({ name: nameError(name), region: region ? undefined : "Choose where the server runs." });
  }

  return (
    <Card className="w-[640px]">
      <form onSubmit={submit} noValidate>
        <CardHeader title="Add a server" />
        <CardBody className="flex flex-col gap-4">
          <div className="grid grid-cols-2 gap-4">
            <Field label="Name" hint="Used as the hostname." error={errors.name}>
              <Input
                mono
                placeholder="fra-web-2"
                value={name}
                onChange={(e) => setName(e.target.value)}
                onBlur={() => name && setErrors({ ...errors, name: nameError(name) })}
              />
            </Field>
            <Field label="Region" hint="Closest to your visitors." error={errors.region}>
              <Select
                options={regions}
                placeholder="Choose a region"
                value={region}
                onValueChange={(v) => {
                  setRegion(v);
                  setErrors({ ...errors, region: undefined });
                }}
              />
            </Field>
          </div>
          <div className="grid grid-cols-2 gap-4">
            <Field label="Server type">
              <Select options={serverTypes} defaultValue="cx22" />
            </Field>
            <Field label="Extra volume" optional hint="Kept when the server is rebuilt.">
              <Input inputMode="numeric" placeholder="50" suffix="GB" />
            </Field>
          </div>
          <Checkbox label="Enable backups" hint="Daily snapshots, kept for 7 days. Adds 20% to the price." />
        </CardBody>
        <CardFooter note="About €15 a month, billed by Hetzner.">
          <Button variant="ghost">Cancel</Button>
          <Button variant="primary" type="submit">
            Create server
          </Button>
        </CardFooter>
      </form>
    </Card>
  );
}
