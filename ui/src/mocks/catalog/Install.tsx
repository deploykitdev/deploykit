import { useId, useState } from "react";
import { useNavigate } from "react-router";
import { Alert } from "../../components/Alert";
import { BackLink } from "../../components/BackLink";
import { Button, IconButton } from "../../components/Button";
import { Card, CardBody, CardFooter, CardHeader } from "../../components/Card";
import { cx } from "../../components/cx";
import { Field } from "../../components/Field";
import { GuideIcon, HealthyIcon, HideIcon, OpenIcon, SecretIcon, ShowIcon, SiteIcon } from "../../components/icons";
import { Input } from "../../components/Input";
import { KeyValueList } from "../../components/KeyValueList";
import { Link, LinkButton } from "../../components/Link";
import { LinkRow } from "../../components/LinkRow";
import { PageHeader } from "../../components/PageHeader";
import { byRoom, downloadMB, formatMemory, install, installed, parts, reserveMB, secrets, standing, template } from "./data";
import { VolumeIcon } from "./icons";
import { AppIcon, Page, ServiceMark, servicesWord } from "./parts";
import { ServerPicker } from "./ServerPicker";
import { usePaths } from "../routes";

export function InstallPage() {
  const paths = usePaths();
  const [server, setServer] = useState(install.server);
  const navigate = useNavigate();
  const running = installed(template)!;
  return (
    <Page tab="Catalog">
      <PageHeader
        back={<BackLink to={paths.catalog}>Catalog</BackLink>}
        documentTitle={[`Install ${template.name}`, "Catalog"]}
        title={
          <span className="flex items-center gap-3">
            <AppIcon name={template.name} />
            Install {template.name}
          </span>
        }
        facts={[template.tagline.replace(/\.$/, ""), `Version ${template.version}`, template.license, servicesWord(template.services.length)]}
      />
      <Alert
        status="info"
        className="mt-6"
        title={
          <>
            {template.name} already runs on this team, at <span className="font-mono">{running.domain}</span>
          </>
        }
        action={
          <Link to={paths.app("analytics")} className="text-ui">
            View that one
          </Link>
        }
      >
        This installs a second, separate one with its own databases. To move the first from {running.version} to {template.version}, update it instead.
      </Alert>

      <div className="mt-6 grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_400px]">
        <Card>
          <div className="flex flex-col gap-3 p-5">
            <div>
              <h2 className="text-sm font-semibold">Where should it run?</h2>
              <p className="mt-0.5 text-ui text-muted">
                {template.name} needs at least {formatMemory(template.minMemoryMB)} of memory. deploykit keeps {formatMemory(reserveMB)} free on every server.
              </p>
            </div>
            <ServerPicker label="Server" servers={byRoom} needsMB={template.minMemoryMB} value={server} onValueChange={setServer} />
          </div>
          <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,2fr)] items-start gap-4 border-t border-line p-5">
            <Field label="Name" hint="How it appears in your apps.">
              <Input name="name" defaultValue={install.name} spellCheck={false} autoComplete="off" />
            </Field>
            <Field
              label="Domain"
              hint={
                <span className="flex items-center gap-1">
                  {server === install.server ? (
                    <>
                      <HealthyIcon aria-hidden className="size-3.5 text-success" />
                      <span>
                        Points at <span className="font-mono">{server}</span>. HTTPS is set up during the install.
                      </span>
                    </>
                  ) : (
                    <span>
                      Points at <span className="font-mono">{install.server}</span>. Change its DNS record to <span className="font-mono">{server}</span>.
                    </span>
                  )}
                </span>
              }
            >
              <Input mono name="domain" prefix="https://" defaultValue={install.domain} spellCheck={false} autoComplete="off" />
            </Field>
          </div>
          <Secrets />
          <Advanced />
          <CardFooter note={`Downloads ${downloadMB} MB and takes about 2 minutes.`}>
            <Button variant="primary" onClick={() => navigate(paths.installing)}>
              Install {template.name}
            </Button>
          </CardFooter>
        </Card>

        <div className="flex flex-col gap-6">
          <Card>
            <CardHeader title="What it brings">{servicesWord(parts.length)}</CardHeader>
            {parts.map((part) => (
              <PartRow key={part.name} part={part} />
            ))}
          </Card>
          <Card>
            <CardHeader title={`About ${template.name}`} />
            <p className="border-b border-line px-5 py-4 text-ui text-muted">Counts visitors, sources and goals without cookies. You add one script to each site you want to measure.</p>
            <div>
              <LinkRow icon={GuideIcon} href="https://plausible.io/docs" className="rounded-b-[7px]">
                Plausible documentation
              </LinkRow>
            </div>
          </Card>
        </div>
      </div>
    </Page>
  );
}

function PartRow({ part }: { part: (typeof parts)[number] }) {
  return (
    <div className="grid grid-cols-[8px_minmax(0,1fr)] gap-x-3 border-line px-5 py-4 [&+&]:border-t">
      <ServiceMark kind={standing(part)} className="mt-1.5" />
      <div className="min-w-0">
        <div className="flex items-baseline gap-3">
          <h3 className="min-w-0 flex-1 truncate font-mono text-sm font-medium">{part.name}</h3>
          <span className="text-xs text-muted">{standing(part) === "public" ? "Web, gets the domain" : "Database"}</span>
        </div>
        <p className="mt-0.5 text-ui text-muted">{part.does}</p>
        <p className="mt-0.5 truncate font-mono text-xs text-muted">
          {part.image}:{part.tag}
        </p>
        <ul className="mt-2 flex flex-col gap-1 text-ui">
          {standing(part) === "public" && (
            <li className="flex items-center gap-1.5">
              <SiteIcon aria-hidden className="size-4 shrink-0 text-muted" />
              <span className="font-mono">{install.domain}</span>
            </li>
          )}
          {part.volumes.map((v) => (
            <li key={v.name} className="flex items-center gap-1.5">
              <VolumeIcon aria-hidden className="size-4 shrink-0 text-muted" />
              <span className="font-mono">{v.name}</span>
              <span className="ml-auto text-xs text-muted">{v.backup ? "Backed up nightly" : "Logs, not backed up"}</span>
            </li>
          ))}
        </ul>
      </div>
    </div>
  );
}

function Secrets() {
  const [shown, setShown] = useState(false);
  return (
    <div className="border-t border-line px-5 py-4">
      <div className="flex items-center gap-2 text-ui">
        <SecretIcon aria-hidden className="size-4 shrink-0 text-muted" />
        <span className="min-w-0 flex-1">
          {secrets.length} secrets are generated for you. <span className="text-muted">Nothing to fill in.</span>
        </span>
        <LinkButton variant="card" aria-expanded={shown} onClick={() => setShown(!shown)}>
          {shown ? "Hide" : "Review"}
        </LinkButton>
      </div>
      {shown && (
        <ul className="mt-2 pl-6">
          {secrets.map((secret) => (
            <SecretRow key={secret.name} {...secret} />
          ))}
        </ul>
      )}
    </div>
  );
}

function SecretRow({ name, value }: { name: string; value: string }) {
  const [revealed, setRevealed] = useState(false);
  return (
    <li className="flex h-9 items-center gap-3 text-ui">
      <span className="w-44 shrink-0 truncate font-mono text-xs text-muted">{name}</span>
      <span className="min-w-0 flex-1 truncate font-mono text-xs">{revealed ? value : "••••••••••••"}</span>
      <IconButton size="sm" icon={revealed ? HideIcon : ShowIcon} label={revealed ? `Hide ${name}` : `Show ${name}`} aria-pressed={revealed} onClick={() => setRevealed(!revealed)} />
    </li>
  );
}

function Advanced() {
  const [open, setOpen] = useState(false);
  const panel = useId();
  return (
    <div className="border-t border-line">
      <h3>
        <button
          type="button"
          aria-expanded={open}
          aria-controls={open ? panel : undefined}
          onClick={() => setOpen(!open)}
          className="flex h-12 w-full items-center gap-2 px-5 text-left text-ui transition-colors duration-100 ease-out hover:bg-row-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus"
        >
          <OpenIcon aria-hidden className={cx("mx-px size-3.5 shrink-0 text-muted transition-transform duration-100 ease-out", open && "rotate-90")} />
          <span className="flex-1">Advanced</span>
          <span className="text-muted">Environment, memory limits, backups, email</span>
        </button>
      </h3>
      {open && (
        <CardBody id={panel} className="pt-0 pl-11">
          <KeyValueList
            items={[
              { label: "Environment", value: "8 variables, all with defaults" },
              { label: "Memory limits", value: "None set" },
              { label: "Backups", value: "Nightly at 03:00" },
              { label: "Email", value: "Not set up. Plausible can't send password resets without it." },
            ]}
          />
        </CardBody>
      )}
    </div>
  );
}
