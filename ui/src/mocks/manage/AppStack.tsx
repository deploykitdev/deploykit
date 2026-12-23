import { Button, buttonClass } from "../../components/Button";
import { Card, CardBody, CardFooter, CardHeader } from "../../components/Card";
import { ExternalIcon } from "../../components/icons";
import { Link } from "../../components/Link";
import { PageHeader } from "../../components/PageHeader";
import { StatusLabel } from "../../components/StatusLabel";
import { Time } from "../../components/Time";
import { Link as RouterLink } from "react-router";
import { now, plausible as app } from "../data";
import { usePaths } from "../routes";
import { released, updatePlan } from "./fixtures";
import { DetailsCard, ResourcesCard } from "./parts";
import { ServiceMap } from "./ServiceMap";
import { AppTitle, Columns, DomainLink, Mono, MoreActions, OpenAppButton, Shell } from "./shell";

const changing = updatePlan.filter((p) => p.next !== p.service.tag).map((p) => p.service.name);

export function AppStack() {
  const paths = usePaths();
  return (
    <Shell app={app} tab="Overview">
      <PageHeader
        title={<AppTitle app={app} />}
        documentTitle={app.name}
        status={<StatusLabel kind="healthy">Healthy</StatusLabel>}
        facts={[<DomainLink key="d" domain={app.domain!} />, <Mono key="s">{app.server}</Mono>, "Version 2.1.4"]}
        actions={
          <>
            <Button>Restart all</Button>
            <OpenAppButton domain={app.domain!}>Open Plausible</OpenAppButton>
            <MoreActions of={app.name} />
          </>
        }
      />
      <ServiceMap app={app} />
      <Columns
        main={
          <>
            <Card>
              <CardHeader title="Version 2.2.0 is available">
                <span>
                  Released <Time date={released} now={now} />
                </span>
              </CardHeader>
              <CardBody className="text-ui">
                Only <Mono>{changing.join(", ")}</Mono> gets a new image. Both databases keep theirs, and their data is backed up first.
              </CardBody>
              <CardFooter
                note={
                  <Link href="https://github.com/plausible/analytics/releases" target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 font-normal!">
                    Release notes
                    <ExternalIcon aria-hidden className="size-3.5 text-muted" />
                  </Link>
                }
              >
                <RouterLink to={paths.update} className={buttonClass()}>
                  Review update
                </RouterLink>
              </CardFooter>
            </Card>
            <DetailsCard
              items={[
                { label: "Source", value: <Link to="#">Plausible in the catalog</Link> },
                { label: "Server", value: <Link to="#" className="font-mono">{app.server}</Link> },
                { label: "Last deployed", value: <Time date={app.services[0].started} now={now} /> },
                { label: "Installed", value: <><Time date={app.created} now={now} /> by Marta Reis</> },
              ]}
            />
          </>
        }
        side={
          <>
            <ResourcesCard
              app={app}
              trends={{
                memory: [18, 18.2, 18.4, 18.3, 18.7, 18.8, 19, 20.4, 20, 20.3, 21, 21.6, 22.2, 22.9],
                cpu: [9, 8, 7, 7, 6, 8, 24, 9, 10, 12, 11, 13, 12, 11],
                disk: [19.62, 19.65, 19.68, 19.7, 19.73, 19.75, 19.77, 19.8, 19.83, 19.87, 19.9, 19.93, 19.97, 20],
              }}
            />
          </>
        }
      />
    </Shell>
  );
}
