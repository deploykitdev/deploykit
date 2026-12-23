import { BackLink } from "../../components/BackLink";
import { Button } from "../../components/Button";
import { Card, CardBody, CardHeader } from "../../components/Card";
import { CopyField } from "../../components/CopyField";
import { Field } from "../../components/Field";
import { OpenIcon, WarningIcon } from "../../components/icons";
import { LineChart } from "../../components/LineChart";
import { Link } from "../../components/Link";
import { LogLines } from "../../components/LogLines";
import { PageHeader } from "../../components/PageHeader";
import { Stat } from "../../components/Stat";
import { Time } from "../../components/Time";
import { Link as RouterLink } from "react-router";
import { now, plausible as app } from "../data";
import { usePaths } from "../routes";
import { disk, diskGB, eventsLog, eventsMemory, hours, memory, split, usedBy } from "./fixtures";
import { DataCard, DetailsCard, serviceStatus } from "./parts";
import { Columns, Mono, MoreActions, Shell } from "./shell";

const service = app.services.find((s) => s.name === "plausible_events_db")!;
const dependents = app.services.filter((s) => usedBy(app, service.name).includes(s.name));
const limit = service.memoryLimitMB!;
const [used, unit] = split(memory(service.memoryMB));
const [size, sizeUnit] = split(disk(diskGB(service)));

export function ServiceDetail() {
  const paths = usePaths();
  return (
    <Shell app={app} tab="Services">
      <PageHeader
        back={<BackLink to={`${paths.app("analytics")}/services`}>Services</BackLink>}
        mono
        title={service.name}
        documentTitle={[service.name, app.name]}
        status={serviceStatus(service)}
        facts={["Database", <Mono key="h">{app.server}</Mono>, <span key="s">Started <Time date={service.started} now={now} /></span>]}
        actions={
          <>
            <Button>Stop</Button>
            <Button>Restart</Button>
            <MoreActions of={service.name} />
          </>
        }
      />
      <Columns
        main={
          <>
            <Card>
              <CardHeader title="Resources">Last 24 hours</CardHeader>
              <div className="grid divide-line border-b border-line sm:grid-cols-3 sm:divide-x">
                <Stat
                  label="Memory"
                  value={used}
                  unit={unit}
                  comparison={{ text: `${Math.round((service.memoryMB / limit) * 100)}% of ${memory(limit)}`, icon: WarningIcon, status: "warning" }}
                  period="At its limit, Docker restarts it"
                  fix={
                    <Link variant="fix" to="#">
                      Raise limit
                    </Link>
                  }
                />
                <Stat label="CPU" value={`${service.cpu}%`} comparison={{ text: "of one core" }} period="Peak 62% at 03:00, during the backup" />
                <Stat label="Data on disk" value={size} unit={sizeUnit} comparison={{ text: `in ${service.volumes!.length} volumes` }} period="Up 0.4 GB in 7 days" />
              </div>
              <CardBody className="pt-2">
                <LineChart
                  label="Memory"
                  labels={hours}
                  series={[{ name: "Memory", values: eventsMemory }]}
                  threshold={{ value: limit / 1024, label: `Limit ${memory(limit)}` }}
                  format={(v) => `${v.toFixed(2)} GB`}
                  formatTick={(v) => (v ? `${v} GB` : "0")}
                  tickEvery={3}
                  width={782}
                  height={188}
                  gutters={{ left: 44, right: 60, top: 28, bottom: 24 }}
                />
              </CardBody>
            </Card>
            <DataCard title="Volumes" services={[service]} />
          </>
        }
        side={
          <>
            <Card>
              <CardHeader title="Connections" />
              <CardBody>
                <Field label="Internal address" hint="Only Plausible's own services can reach it.">
                  <CopyField value={`http://${service.name}:${service.port}`} copyLabel="Copy internal address" />
                </Field>
              </CardBody>
              <div className="border-t border-line">
                <p className="px-5 pt-4 pb-1 text-ui font-medium">Used by</p>
                {dependents.map((s) => (
                  <RouterLink
                    key={s.name}
                    to="#"
                    className="flex h-11 items-center gap-3 px-5 text-ui transition-colors duration-100 ease-out hover:bg-row-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus"
                  >
                    <Mono>{s.name}</Mono>
                    {serviceStatus(s)}
                    <OpenIcon aria-hidden className="ml-auto size-3.5 text-muted" />
                  </RouterLink>
                ))}
                <p className="px-5 pt-1 pb-4 text-xs text-muted">While this is stopped, Plausible shows no stats and counts no page views.</p>
              </div>
            </Card>
            <DetailsCard
              items={[
                { label: "Image", value: service.image, mono: true },
                { label: "Tag", value: service.tag, mono: true },
                { label: "Template", value: <Link to="#">Plausible 2.1.4</Link> },
                { label: "Health check", value: <><Mono>GET /ping</Mono>, every 30s</> },
                { label: "Restarts", value: "None in 24 hours" },
                { label: "Restart policy", value: "Unless stopped" },
                { label: "Network", value: app.slug, mono: true },
              ]}
            />
          </>
        }
      />
      <Card className="mt-6 overflow-hidden">
        <CardHeader title="Logs">
          <Link variant="card" to="#">
            Open logs
          </Link>
        </CardHeader>
        <LogLines aria-label="Latest log lines" lines={eventsLog} />
      </Card>
    </Shell>
  );
}
