import type { ReactNode } from "react";
import type { Template, TemplateNeed, TemplateService } from "../../api";
import { Card, CardHeader } from "../../components/Card";
import { PortIcon, SiteIcon, VolumeIcon, type Icon } from "../../components/icons";
import { mono, MonoText } from "../../components/MonoText";
import { ServiceMark, type Standing } from "../../components/ServiceMark";
import { t } from "../../lang";
import { kindTitle, lastingStandings, needTitle, serviceStanding, servicesText } from "./template";

export function Services({ app }: { app: Template }) {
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
              {d.about ? t("Opens in the browser: {about}", { about: d.about }) : t("Opens in the browser")}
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
