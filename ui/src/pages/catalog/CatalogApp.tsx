import { useEffect, useState, type ReactNode } from "react";
import { Link as RouterLink, useLocation, useNavigate, useParams } from "react-router";
import { api, ApiError, toApiError, type Template, type TemplateNeed, type TemplateService } from "../../api";
import { Alert } from "../../components/Alert";
import { AppLogo } from "../../components/AppLogo";
import { BackLink } from "../../components/BackLink";
import { Button, buttonClass } from "../../components/Button";
import { Card, CardFooter, CardHeader } from "../../components/Card";
import { EmptyState } from "../../components/EmptyState";
import { CatalogIcon, GuideIcon, PortIcon, RepositoryIcon, SiteIcon, VolumeIcon, type Icon } from "../../components/icons";
import { KeyValueList } from "../../components/KeyValueList";
import { LinkRow } from "../../components/LinkRow";
import { Markdown } from "../../components/Markdown";
import { mono, MonoText } from "../../components/MonoText";
import { PageHeader } from "../../components/PageHeader";
import { ServiceMark, type Standing } from "../../components/ServiceMark";
import { SkeletonGroup, SkeletonText } from "../../components/Skeleton";
import { t } from "../../lang";
import { useOrganization } from "../organization/OrganizationLayout";
import { size, written } from "../servers/usage";
import { asked, kindTitle, lastingStandings, licenseName, needTitle, serviceStanding, servicesText } from "./template";

const columnsClass = "mt-6 grid grid-cols-[minmax(0,1fr)] items-start gap-6 lg:grid-cols-[minmax(0,1fr)_400px]";

export type CatalogAppViewProps = {
  organizationId: string;
  catalogSearch?: string;
  app?: Template;
  loadError?: ApiError | null;
  onRetry?: () => void;
};

export function CatalogAppView({ organizationId, catalogSearch = "", app, loadError, onRetry }: CatalogAppViewProps) {
  const catalog = `/${organizationId}/catalog`;
  const back = <BackLink to={catalog + catalogSearch}>{t("Catalog")}</BackLink>;
  if (loadError?.status === 404) {
    return (
      <>
        <PageHeader title={t("App not found")} back={back} />
        <Card className="mt-6">
          <EmptyState
            icon={CatalogIcon}
            title={t("The catalog has no such app")}
            actions={
              <RouterLink to={catalog} className={buttonClass()}>
                {t("Go to the catalog")}
              </RouterLink>
            }
          >
            {t("It may have been removed, or the link is wrong.")}
          </EmptyState>
        </Card>
      </>
    );
  }
  if (loadError) {
    return (
      <>
        <PageHeader title={t("Catalog app")} back={back} />
        <Alert
          status="error"
          className="mt-6"
          title={t("Couldn't load the app")}
          action={
            <Button size="sm" onClick={onRetry}>
              {t("Try again")}
            </Button>
          }
        >
          {loadError.message}
        </Alert>
      </>
    );
  }
  if (!app) return <LoadingApp back={back} />;
  return (
    <>
      <PageHeader
        back={back}
        documentTitle={[app.name, t("Catalog")]}
        title={
          <span className="flex items-center gap-3">
            <AppLogo name={app.name} src={app.logoUrl} srcDark={app.logoDarkUrl} size="lg" />
            <span className="truncate">{app.name}</span>
          </span>
        }
        facts={[app.tagline.replace(/\.$/, "")]}
        actions={
          <RouterLink to={`${catalog}/${app.slug}/install`} className={buttonClass({ variant: "primary" })}>
            {t("Install {name}", { name: app.name })}
          </RouterLink>
        }
      />
      <div className={columnsClass}>
        <div className="flex min-w-0 flex-col gap-6">
          <Card>
            <CardHeader title={t("About {name}", { name: app.name })} />
            <Markdown className="px-4 py-5 sm:px-5">{app.readme}</Markdown>
          </Card>
          <Services app={app} />
        </div>
        <div className="flex min-w-0 flex-col gap-6">
          <Details app={app} />
          <Setup app={app} />
          <NextSteps app={app} />
        </div>
      </div>
    </>
  );
}

function Details({ app }: { app: Template }) {
  return (
    <Card>
      <CardHeader title={t("Details")} />
      <KeyValueList
        className="px-4 py-3 sm:px-5"
        items={[
          { label: t("Version"), value: app.version },
          { label: t("Memory"), value: t("{size} recommended", { size: written(size(app.recommendedMemory)) }) },
          { label: t("Category"), value: app.categoryTitle },
          { label: t("License"), value: licenseName(app.license) },
        ]}
      />
      <div className="border-t border-line">
        {app.links.website && (
          <LinkRow icon={SiteIcon} href={app.links.website} className="first:rounded-t-none">
            {t("Website")}
          </LinkRow>
        )}
        {app.links.docs && (
          <LinkRow icon={GuideIcon} href={app.links.docs} className="first:rounded-t-none">
            {t("Documentation")}
          </LinkRow>
        )}
        <LinkRow icon={RepositoryIcon} href={app.links.source} className="first:rounded-t-none">
          {t("Source code")}
        </LinkRow>
      </div>
    </Card>
  );
}

function Services({ app }: { app: Template }) {
  return (
    <Card>
      <CardHeader title={t("What it runs")}>{servicesText(lastingStandings(app).length)}</CardHeader>
      <ul>
        {app.services.map((s) => (
          <ServiceRow key={s.name} app={app} service={s} />
        ))}
        {app.needs?.map((need) => (
          <NeedRow key={need.name} need={need} />
        ))}
      </ul>
    </Card>
  );
}

function ServiceRow({ app, service: s }: { app: Template; service: TemplateService }) {
  const volumes = [...new Set(s.mounts?.flatMap((m) => m.volume ?? []))];
  const role = s.runOnce ? t("Runs once on each deploy") : s.kind ? kindTitle(s.kind) : undefined;
  return (
    <Part standing={serviceStanding(app, s)} title={<span className="font-mono">{s.name}</span>} role={role} about={s.about}>
      <p className="mt-0.5 font-mono text-xs break-all text-muted">{s.image}</p>
      <Traits>
        {app.domains
          ?.filter((d) => d.service === s.name)
          .map((d) => (
            <Trait key={d.name} icon={SiteIcon}>
              {d.about ? t("Gets a domain: {about}", { about: d.about }) : t("Gets a domain")}
            </Trait>
          ))}
        {app.ports
          ?.filter((p) => p.service === s.name)
          .map((p) => (
            <Trait key={p.name} icon={PortIcon}>
              {p.about ? t("Opens a {protocol} port: {about}", { protocol: p.protocol.toUpperCase(), about: p.about }) : t("Opens a {protocol} port", { protocol: p.protocol.toUpperCase() })}
            </Trait>
          ))}
        {volumes.map((volume) => (
          <Trait key={volume} icon={VolumeIcon}>
            <MonoText>{t("Keeps data in {volume}", { volume: mono(volume) })}</MonoText>
          </Trait>
        ))}
      </Traits>
    </Part>
  );
}

function NeedRow({ need }: { need: TemplateNeed }) {
  return <Part standing="database" title={needTitle(need)} role={t("Set up by deploykit")} about={need.about} />;
}

function Part({ standing, title, role, about, children }: { standing: Standing; title: ReactNode; role?: string; about?: string; children?: ReactNode }) {
  return (
    <li className="grid grid-cols-[8px_minmax(0,1fr)] gap-x-3 border-line px-4 py-4 sm:px-5 [&+&]:border-t">
      <ServiceMark kind={standing} className="mt-1.5" />
      <div className="min-w-0">
        <div className="flex items-baseline gap-3">
          <h3 className="min-w-0 flex-1 truncate text-sm font-medium">{title}</h3>
          {role && <span className="shrink-0 text-xs text-muted">{role}</span>}
        </div>
        {about && <p className="mt-0.5 text-ui text-muted">{about}</p>}
        {children}
      </div>
    </li>
  );
}

function Traits({ children }: { children: ReactNode }) {
  return <ul className="mt-2 flex flex-col gap-1 text-ui empty:hidden">{children}</ul>;
}

function Trait({ icon: Icon, children }: { icon: Icon; children: ReactNode }) {
  return (
    <li className="flex items-start gap-1.5">
      <Icon aria-hidden className="mt-0.5 size-4 shrink-0 text-muted" />
      <span className="min-w-0">{children}</span>
    </li>
  );
}

function Setup({ app }: { app: Template }) {
  const { questions, groups, secrets } = asked(app);
  if (questions.length + groups.length + secrets === 0) return null;
  return (
    <Card>
      <CardHeader title={t("What it asks for")} />
      {questions.length + groups.length === 0 ? (
        <p className="px-4 py-4 text-ui text-muted sm:px-5">{t("Nothing beyond where to run it.")}</p>
      ) : (
        <ul className="py-1.5 text-ui">
          {questions.map((q) => (
            <Ask key={q.label} label={q.label} note={q.optional ? t("Optional") : q.default !== undefined ? t("Has a default") : t("Required")} />
          ))}
          {groups.map((g) => (
            <Ask
              key={g.title}
              label={g.title}
              note={g.optional ? t("{n, plural, one {# optional setting} other {# optional settings}}", { n: g.count }) : t("{n, plural, one {# setting} other {# settings}}", { n: g.count })}
            />
          ))}
        </ul>
      )}
      {secrets > 0 && <CardFooter note={t("{n, plural, one {# secret is} other {# secrets are}} generated for you.", { n: secrets })} />}
    </Card>
  );
}

function Ask({ label, note }: { label: string; note: string }) {
  return (
    <li className="flex min-h-8 items-center gap-3 px-4 py-1 sm:px-5">
      <span className="min-w-0 flex-1">{label}</span>
      <span className="shrink-0 text-muted">{note}</span>
    </li>
  );
}

function NextSteps({ app }: { app: Template }) {
  if (!app.next?.length) return null;
  return (
    <Card>
      <CardHeader title={t("Once it's running")} />
      <ol className="flex flex-col gap-4 px-4 py-5 text-ui sm:px-5">
        {app.next.map((step, i) => (
          <li key={step.title} className="grid grid-cols-[16px_minmax(0,1fr)] gap-x-2">
            <span className="text-muted tabular-nums">{i + 1}</span>
            <div>
              <p className="font-medium">{step.title}</p>
              {step.text && <p className="mt-0.5 text-muted">{step.text}</p>}
            </div>
          </li>
        ))}
      </ol>
    </Card>
  );
}

function LoadingApp({ back }: { back: ReactNode }) {
  return (
    <>
      <PageHeader title={<SkeletonText size="metric" width={180} />} documentTitle={t("Catalog")} back={back} facts={[<SkeletonText size="sm" width={280} />]} />
      <SkeletonGroup label={t("Loading the app")} className={columnsClass}>
        {[
          [80, 95, 60, 88, 72],
          [60, 72, 50, 64],
        ].map((widths, i) => (
          <Card key={i} className="flex flex-col gap-3 p-5">
            {widths.map((width) => (
              <SkeletonText key={width} width={`${width}%`} />
            ))}
          </Card>
        ))}
      </SkeletonGroup>
    </>
  );
}

export function CatalogAppPage() {
  const { template = "" } = useParams();
  const cameFrom: { catalogSearch?: string } | null = useLocation().state;
  const { organization } = useOrganization();
  const navigate = useNavigate();
  const [loaded, setLoaded] = useState<{ slug: string; app?: Template; error?: ApiError }>();
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    let cancelled = false;
    api
      .template(template)
      .then((app) => !cancelled && setLoaded({ slug: template, app }))
      .catch((err) => {
        if (cancelled) return;
        if (err instanceof ApiError && err.status === 401) {
          navigate("/login", { replace: true });
          return;
        }
        setLoaded({ slug: template, error: toApiError(err) });
      });
    return () => {
      cancelled = true;
    };
  }, [template, attempt, navigate]);

  const forThisApp = loaded?.slug === template ? loaded : undefined;
  return (
    <CatalogAppView
      organizationId={organization.id}
      catalogSearch={cameFrom?.catalogSearch}
      app={forThisApp?.app}
      loadError={forThisApp?.error}
      onRetry={() => {
        setLoaded(undefined);
        setAttempt((n) => n + 1);
      }}
    />
  );
}
