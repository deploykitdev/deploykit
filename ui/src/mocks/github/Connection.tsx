import { Alert } from "../../components/Alert";
import { BackLink } from "../../components/BackLink";
import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { Card, CardBody, CardFooter, CardHeader } from "../../components/Card";
import { Cell, DataTable, foldCell, foldTitle, HeaderCell, Row, RowTitle, TableBody, TableHead } from "../../components/DataTable";
import { EmptyState } from "../../components/EmptyState";
import { ExternalIcon, RepositoryIcon } from "../../components/icons";
import { KeyValueList } from "../../components/KeyValueList";
import { PageHeader } from "../../components/PageHeader";
import { StatusLabel } from "../../components/StatusLabel";
import { Time } from "../../components/Time";
import { now } from "../data";
import { Mono } from "../manage/shell";
import { usePaths } from "../routes";
import { DisconnectMenu } from "./DisconnectMenu";
import { appsOf, northwind, type GitHubConnection, type GitHubProblem } from "./fixtures";
import { gitHubPaths } from "./paths";
import { problems } from "./problems";

export function GitHubConnectionPage({
  connection: c = northwind,
  problem,
  admin = true,
  disconnecting = false,
}: {
  connection?: GitHubConnection;
  problem?: GitHubProblem;
  admin?: boolean;
  disconnecting?: boolean;
}) {
  const { settings } = usePaths();
  const trouble = problem && problems[problem];

  return (
    <>
      <PageHeader
        back={<BackLink to={`${settings}/${gitHubPaths.hosts}`}>Git</BackLink>}
        title={c.account}
        documentTitle={[c.account, "Git", "Settings"]}
        mono
        status={<StatusLabel kind={trouble?.status ?? "healthy"}>{trouble?.word ?? "Connected"}</StatusLabel>}
        facts={["GitHub", <span>Connected <Time date={c.added} now={now} /> by {c.by}</span>]}
        actions={admin && <DisconnectMenu account={c.account} installed={problem !== "uninstalled"} apps={appsOf(c).length} asking={disconnecting} />}
      />
      <div className="mt-6 flex flex-col gap-6">
        {trouble && (
          <Alert
            status={trouble.status === "error" ? "error" : "warning"}
            title={trouble.title}
            action={
              admin &&
              trouble.fix && (
                <Button size="sm" icon={ExternalIcon}>
                  {trouble.fix}
                </Button>
              )
            }
          >
            {trouble.body}
          </Alert>
        )}
        {problem !== "uninstalled" && <RepositoriesCard connection={c} admin={admin} />}
        <Card>
          <CardHeader title="GitHub app" />
          <CardBody className="py-3 max-sm:px-4">
            <KeyValueList
              items={[
                { label: "Name", value: c.appName, mono: true },
                ...(problem === "uninstalled"
                  ? []
                  : [
                      { label: "Code", value: "Read only" },
                      { label: "Deployments", value: problem === "permissions" ? "Not allowed yet" : "Read and write" },
                    ]),
              ]}
            />
          </CardBody>
        </Card>
      </div>
    </>
  );
}

function RepositoriesCard({ connection: c, admin }: { connection: GitHubConnection; admin: boolean }) {
  const count = c.repositories.length;
  const change = admin && <Button icon={ExternalIcon}>{count === 0 ? "Choose on GitHub" : "Change on GitHub"}</Button>;
  return (
    <Card>
      <CardHeader title="Repositories" />
      {count === 0 ? (
        <EmptyState icon={RepositoryIcon} title="No repositories yet" actions={change}>
          Give the app a repository on GitHub, and it shows up here.
        </EmptyState>
      ) : (
        <>
          <DataTable>
            <TableHead className={foldCell}>
              <HeaderCell>Repository</HeaderCell>
              <HeaderCell className={foldCell}>Apps</HeaderCell>
              <HeaderCell className={foldCell}>Last push</HeaderCell>
            </TableHead>
            <TableBody>
              {c.repositories.map((r) => {
                const pushed = <Time date={r.pushed} now={now} />;
                const apps = r.apps.length > 0 ? r.apps.join(", ") : "Not deployed";
                return (
                  <Row key={r.name}>
                    <Cell className={foldTitle}>
                      <RowTitle
                        title={
                          <span className="flex items-center gap-2">
                            <span className="truncate font-mono">{r.name}</span>
                            {r.private && <Badge className="font-normal">Private</Badge>}
                          </span>
                        }
                        meta={[<Mono>{r.branch}</Mono>]}
                        folded={[pushed, apps]}
                      />
                    </Cell>
                    <Cell className={foldCell}>{r.apps.length > 0 ? <Mono>{apps}</Mono> : <span className="text-muted">{apps}</span>}</Cell>
                    <Cell className={foldCell}>{pushed}</Cell>
                  </Row>
                );
              })}
            </TableBody>
          </DataTable>
          <CardFooter note={`Showing ${count} of ${count} repositories`}>{change}</CardFooter>
        </>
      )}
    </Card>
  );
}
