import { Button } from "../../components/Button";
import { Card, CardHeader } from "../../components/Card";
import { Link } from "../../components/Link";
import { LogLines } from "../../components/LogLines";
import { PageHeader } from "../../components/PageHeader";
import { StatusLabel } from "../../components/StatusLabel";
import { Time } from "../../components/Time";
import { now, uptimeKuma as app } from "../data";
import { kumaLog } from "./fixtures";
import { DataCard, DetailsCard, ResourcesCard } from "./parts";
import { AppTitle, Columns, DomainLink, Mono, MoreActions, OpenAppButton, Shell } from "./shell";

const [only] = app.services;

export function AppSingle() {
  return (
    <Shell app={app} tab="Overview">
      <PageHeader
        title={<AppTitle app={app} />}
        documentTitle={app.name}
        status={<StatusLabel kind="healthy">Healthy</StatusLabel>}
        facts={[
          <DomainLink key="d" domain={app.domain!} />,
          <Mono key="s">{app.server}</Mono>,
          "Version 1.23.16",
        ]}
        actions={
          <>
            <Button>Restart</Button>
            <OpenAppButton domain={app.domain!}>Open Uptime Kuma</OpenAppButton>
            <MoreActions of={app.name} />
          </>
        }
      />
      <Columns
        main={
          <>
            <Card className="overflow-hidden">
              <CardHeader title="Logs">
                <Link variant="card" to="#">
                  Open logs
                </Link>
              </CardHeader>
              <LogLines aria-label="Latest log lines" lines={kumaLog} />
            </Card>
            <DataCard services={app.services} />
          </>
        }
        side={
          <>
            <ResourcesCard
              app={app}
              trends={{
                memory: [13.2, 13.4, 13.3, 13.5, 13.4, 13.6, 13.5, 13.7, 13.6, 13.7, 13.6, 13.8, 13.7, 13.8],
                cpu: [10, 12, 9, 11, 10, 13, 11, 10, 12, 11, 14, 10, 12, 11],
                disk: [3.92, 3.93, 3.93, 3.94, 3.95, 3.95, 3.96, 3.97, 3.97, 3.98, 3.98, 3.99, 4, 4],
              }}
            />
            <DetailsCard
              items={[
                { label: "Source", value: <Link to="#">Uptime Kuma in the catalog</Link> },
                { label: "Image", value: only.image, mono: true },
                { label: "Version", value: "1.23.16, the latest" },
                { label: "Running since", value: <Time date={only.started} now={now} /> },
                { label: "Installed", value: <><Time date={app.created} now={now} /> by Marta Reis</> },
              ]}
            />
          </>
        }
      />
    </Shell>
  );
}
