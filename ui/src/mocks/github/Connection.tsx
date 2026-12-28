import { useState, type ReactNode } from "react";
import { useNavigate } from "react-router";
import { Alert } from "../../components/Alert";
import { BackLink } from "../../components/BackLink";
import { Badge } from "../../components/Badge";
import { Button, IconButton } from "../../components/Button";
import { Card, CardBody, CardFooter, CardHeader } from "../../components/Card";
import { Cell, DataTable, foldCell, foldTitle, HeaderCell, Row, RowTitle, TableBody, TableHead } from "../../components/DataTable";
import { Dialog } from "../../components/Dialog";
import { EmptyState } from "../../components/EmptyState";
import { ExternalIcon, MoreIcon, RepositoryIcon } from "../../components/icons";
import { KeyValueList } from "../../components/KeyValueList";
import { Menu, MenuItem, MenuPopup, MenuTrigger } from "../../components/Menu";
import { PageHeader } from "../../components/PageHeader";
import { StatusLabel, type StatusKind } from "../../components/StatusLabel";
import { Time } from "../../components/Time";
import { useToast } from "../../components/Toast";
import { now } from "../data";
import { Mono } from "../manage/shell";
import { usePaths } from "../routes";
import { appsOf, northwind, type GitHubConnection, type GitHubProblem } from "./fixtures";

type ProblemCopy = { status: StatusKind; word: string; title: string; body: ReactNode; fix?: string };

const problems: Record<GitHubProblem, ProblemCopy> = {
  uninstalled: {
    status: "error",
    word: "Uninstalled",
    title: "The app was uninstalled on GitHub",
    body: "Your apps keep running, but deploykit can't read their code, so nothing new deploys.",
    fix: "Install again",
  },
  suspended: {
    status: "error",
    word: "Suspended",
    title: "The app is suspended on GitHub",
    body: "Your apps keep running, but nothing new deploys until an owner of the account lifts the suspension.",
    fix: "Open on GitHub",
  },
  unreachable: {
    status: "warning",
    word: "Pushes don't arrive",
    title: "GitHub can't reach this deploykit",
    body: (
      <>
        <Mono>deploykit.home.arpa</Mono> only works inside your network, so pushes don't deploy. You can still deploy by hand.
      </>
    ),
  },
  permissions: {
    status: "warning",
    word: "Needs approval",
    title: "deploykit needs one more permission",
    body: "Deployments go on, but they don't show on their commits until an owner of the account approves it.",
    fix: "Review on GitHub",
  },
};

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
  const navigate = useNavigate();
  const toast = useToast();
  const [asking, setAsking] = useState(disconnecting);
  const trouble = problem && problems[problem];
  const apps = appsOf(c).length;

  return (
    <>
      <PageHeader
        back={<BackLink to={`${settings}/connections`}>Connections</BackLink>}
        title={c.account}
        documentTitle={[c.account, "Connections", "Settings"]}
        mono
        status={<StatusLabel kind={trouble?.status ?? "healthy"}>{trouble?.word ?? "Connected"}</StatusLabel>}
        facts={["GitHub", <>Connected <Time date={c.added} now={now} /> by {c.by}</>]}
        actions={
          admin && (
            <Menu>
              <MenuTrigger render={<IconButton icon={MoreIcon} label={`Actions for ${c.account}`} variant="secondary" />} />
              <MenuPopup align="end">
                <MenuItem destructive onClick={() => setAsking(true)}>
                  Disconnect
                </MenuItem>
              </MenuPopup>
            </Menu>
          )
        }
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
                { label: "Code", value: "Read" },
                { label: "Deployments", value: problem === "permissions" ? "Waiting for approval" : "Read and write" },
                { label: "Last push", value: problem === "unreachable" ? "None yet" : <Time date={c.lastPush} now={now} /> },
              ]}
            />
          </CardBody>
        </Card>
      </div>
      <Dialog
        open={asking}
        onOpenChange={(open) => !open && setAsking(false)}
        title={`Disconnect ${c.account}?`}
        description={
          <>
            {apps > 0 && `${apps} apps deploy from it. They keep running, but pushes stop deploying them. `}
            deploykit uninstalls its app and deletes the key. The app stays listed on GitHub until you delete it there.
          </>
        }
        actionLabel="Disconnect"
        onAction={() => {
          setAsking(false);
          toast.add({ title: `${c.account} disconnected` });
          navigate(`${settings}/connections`);
        }}
      />
    </>
  );
}

function RepositoriesCard({ connection: c, admin }: { connection: GitHubConnection; admin: boolean }) {
  const count = c.repositories.length;
  const change = admin && <Button icon={ExternalIcon}>Change on GitHub</Button>;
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
                      <span className="flex min-w-0 items-center gap-3">
                        <RowTitle mono title={r.name} meta={[<Mono>{r.branch}</Mono>]} folded={[pushed, apps]} />
                        {r.private && <Badge>Private</Badge>}
                      </span>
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
