import type { AttentionItem } from "../../components/AttentionList";
import { Button } from "../../components/Button";
import { Link } from "../../components/Link";
import { PageHeader } from "../../components/PageHeader";
import { ProblemsStatus } from "../../components/ProblemsStatus";
import { Time } from "../../components/Time";
import { at, now, supabase as app } from "../data";
import { DetailsCard, ResourcesCard } from "./parts";
import { ServiceMap } from "./ServiceMap";
import { AppTitle, Columns, DomainLink, Mono, MoreActions, OpenAppButton, realtimeProblem, Shell } from "./shell";

const studio = app.services.find((s) => s.name === "studio")!;

const realtime: AttentionItem = {
  id: "realtime",
  kind: "error",
  title: realtimeProblem.title,
  description: "Live updates don't reach your users.",
  since: realtimeProblem.since,
  action: { label: "Open log", to: "#" },
};

const more: AttentionItem[] = [
  {
    id: "backup",
    kind: "warning",
    title: <><Mono>db</Mono> backup failed</>,
    description: "The newest copy is 2 days old.",
    since: at(3, 0),
    action: { label: "View backups", to: "#" },
  },
  {
    id: "cert",
    kind: "warning",
    title: <><Mono>studio.backend.northwind.dev</Mono> can't renew</>,
    description: "Its certificate expires in 6 days.",
    since: at(4, 12),
    action: { label: "View domain", to: "#" },
  },
];

/**
 * several adds two more problems; open opens the status, for the design
 * screens.
 */
export function AppLarge({ several, open }: { several?: boolean; open?: boolean }) {
  return (
    <Shell app={app} tab="Overview">
      <PageHeader
        title={<AppTitle app={app} />}
        documentTitle={app.name}
        status={<ProblemsStatus kind="warning" label="Degraded" items={several ? [realtime, ...more] : [realtime]} now={now} defaultOpen={open} />}
        facts={[<DomainLink key="d" domain={app.domain!} />, <Mono key="s">{app.server}</Mono>, "Version 2026.11.24"]}
        actions={
          <>
            <Button>Restart all</Button>
            <OpenAppButton domain={studio.domain!}>Open Studio</OpenAppButton>
            <MoreActions of={app.name} />
          </>
        }
      />
      <ServiceMap app={app} />
      <Columns
        main={
          <>
            <DetailsCard
              items={[
                { label: "Source", value: <Link to="#">Supabase in the catalog</Link> },
                { label: "Version", value: "2026.11.24, the latest" },
                { label: "Server", value: <Link to="#" className="font-mono">{app.server}</Link> },
                { label: "Last deployed", value: <Time date={studio.started} now={now} /> },
                { label: "Installed", value: <><Time date={app.created} now={now} /> by Inês Duarte</> },
              ]}
            />
          </>
        }
        side={
          <>
            <ResourcesCard
              app={app}
              trends={{
                memory: [21.2, 21.4, 21.3, 21.6, 21.5, 21.8, 22, 21.9, 22.1, 22.2, 21.6, 22.3, 21.8, 22.1],
                cpu: [9, 8, 8, 7, 8, 22, 10, 9, 11, 10, 13, 12, 12, 11],
                disk: [9.8, 9.82, 9.83, 9.85, 9.86, 9.88, 9.9, 9.91, 9.93, 9.94, 9.96, 9.97, 9.99, 10],
              }}
            />
          </>
        }
      />
    </Shell>
  );
}
