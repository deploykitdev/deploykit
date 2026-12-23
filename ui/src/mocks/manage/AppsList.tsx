import type { ReactNode } from "react";
import { Link as RouterLink } from "react-router";
import { buttonClass } from "../../components/Button";
import { Card, CardFooter } from "../../components/Card";
import { ActionCell, ActionHeader, Cell, DataTable, HeaderCell, Row, RowTitle, TableBody, TableHead } from "../../components/DataTable";
import { FilterBar } from "../../components/FilterBar";
import { AddIcon, RepositoryIcon, SearchIcon, type Icon } from "../../components/icons";
import { Input } from "../../components/Input";
import { PageHeader } from "../../components/PageHeader";
import { Segmented } from "../../components/Segmented";
import { Select } from "../../components/Select";
import { StatusLabel } from "../../components/StatusLabel";
import { Time } from "../../components/Time";
import { now, servers, type Source } from "../data";
import { usePaths } from "../routes";
import { AppIcon } from "./AppIcon";
import { isHealthy, listedApps, memory } from "./fixtures";
import { CatalogIcon, ImageIcon } from "./icons";
import { MarkLegend, ServiceMarks } from "./parts";
import { DomainLink, Mono, realtimeProblem, Shell } from "./shell";

const degraded = listedApps.filter((a) => !isHealthy(a.parts)).length;

const drawn = new Set(["analytics", "backend", "status"]);

export function AppsList() {
  const paths = usePaths();
  return (
    <Shell tab="Apps">
      <PageHeader
        title="Apps"
        facts={["What the team runs on its servers"]}
        actions={
          <>
            <RouterLink to={paths.catalog} className={buttonClass()}>
              Browse catalog
            </RouterLink>
            <RouterLink to={paths.newApp} className={buttonClass({ variant: "primary" })}>
              <AddIcon aria-hidden />
              New app
            </RouterLink>
          </>
        }
      />
      <div className="mt-6">
        <FilterBar
          search={<Input type="search" icon={SearchIcon} placeholder="Find an app or domain" aria-label="Find an app or domain" />}
          end={
            <Select
              prefix="Sort by"
              defaultValue="problems"
              options={[
                { value: "problems", label: "Problems first" },
                { value: "deployed", label: "Last deployed" },
                { value: "memory", label: "Memory" },
                { value: "name", label: "Name" },
              ]}
            />
          }
        >
          <Segmented
            aria-label="Health"
            defaultValue="all"
            options={[
              { value: "all", label: "All", count: listedApps.length },
              { value: "healthy", label: "Healthy", count: listedApps.length - degraded },
              { value: "degraded", label: "Degraded", count: degraded },
            ]}
          />
          <Select
            aria-label="Source"
            className="w-36"
            defaultValue="all"
            options={[
              { value: "all", label: "Any source" },
              { value: "catalog", label: "Catalog" },
              { value: "git", label: "Git" },
              { value: "image", label: "Docker image" },
            ]}
          />
          <Select
            aria-label="Server"
            className="w-36"
            defaultValue="all"
            options={[{ value: "all", label: "Any server" }, ...servers.map((s) => ({ value: s.name, label: <Mono>{s.name}</Mono> }))]}
          />
        </FilterBar>
        <Card>
          <DataTable>
            <TableHead>
              <HeaderCell>App</HeaderCell>
              <HeaderCell>Status</HeaderCell>
              <HeaderCell>Source</HeaderCell>
              <HeaderCell>Services</HeaderCell>
              <HeaderCell>Server</HeaderCell>
              <HeaderCell align="right">Memory</HeaderCell>
              <HeaderCell align="right">Last deployed</HeaderCell>
              <ActionHeader />
            </TableHead>
            <TableBody>
              {listedApps.map((app) => (
                <Row key={app.slug}>
                  <Cell>
                    <div className="flex items-center gap-3">
                      <AppIcon app={app} />
                      <RowTitle
                        title={
                          <RouterLink to={drawn.has(app.slug) ? paths.app(app.slug) : "#"} className="focus-ring rounded underline-offset-2 hover:underline">
                            {app.name}
                          </RouterLink>
                        }
                        meta={app.domain ? [<DomainLink key="d" domain={app.domain} quiet bare />] : undefined}
                      />
                    </div>
                  </Cell>
                  <Cell>
                    {isHealthy(app.parts) ? (
                      <StatusLabel kind="healthy">Healthy</StatusLabel>
                    ) : (
                      <>
                        <StatusLabel kind="warning">Degraded</StatusLabel>
                        <p className="pl-5.5 text-xs text-muted">{realtimeProblem.title}</p>
                      </>
                    )}
                  </Cell>
                  <Cell>
                    <SourceFacts source={app.source} />
                  </Cell>
                  <Cell>
                    <span className="flex items-center gap-2">
                      <span className="w-4 text-right tabular-nums">{app.parts.length}</span>
                      <ServiceMarks services={app.parts} named />
                    </span>
                  </Cell>
                  <Cell>
                    <Mono>{app.server}</Mono>
                  </Cell>
                  <Cell align="right">{memory(app.memoryMB)}</Cell>
                  <Cell align="right" className="text-muted">
                    <Time date={app.deployed} now={now} />
                  </Cell>
                  <ActionCell label={`More actions for ${app.name}`} />
                </Row>
              ))}
            </TableBody>
          </DataTable>
          <CardFooter note={`Showing 1–${listedApps.length} of ${listedApps.length} apps`}>
            <MarkLegend />
          </CardFooter>
        </Card>
      </div>
    </Shell>
  );
}

function SourceFacts({ source }: { source: Source }) {
  const paths = usePaths();
  let icon: Icon;
  let title: ReactNode;
  let version: ReactNode;
  switch (source.kind) {
    case "git":
      icon = RepositoryIcon;
      title = <Mono>{source.repo}</Mono>;
      version = (
        <Mono>
          {source.branch} {source.commit}
        </Mono>
      );
      break;
    case "image": {
      const [image, tag] = source.image.split(":");
      icon = ImageIcon;
      title = <Mono>{image}</Mono>;
      version = <Mono>{tag}</Mono>;
      break;
    }
    case "catalog":
      icon = CatalogIcon;
      title = "Catalog";
      version = (
        <span className="flex gap-3">
          {source.version}
          {source.latest && source.latest !== source.version && (
            <RouterLink to={paths.update} className="focus-ring rounded text-fg underline-offset-2 hover:underline">
              Update to {source.latest}
            </RouterLink>
          )}
        </span>
      );
  }
  const SourceIcon = icon;
  return (
    <div className="grid grid-cols-[16px_minmax(0,1fr)] items-center gap-x-2">
      <SourceIcon aria-hidden className="size-4 text-muted" />
      <p className="truncate">{title}</p>
      <div className="col-start-2 text-xs text-muted">{version}</div>
    </div>
  );
}
