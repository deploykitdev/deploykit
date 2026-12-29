import { useNavigate } from "react-router";
import { Card } from "../../components/Card";
import { EmptyState } from "../../components/EmptyState";
import { BranchIcon } from "../../components/icons";
import { Time } from "../../components/Time";
import { ConnectCard, connectionCount, ConnectionRow, ConnectionTable, type ConnectionTrouble } from "../../pages/settings/ConnectionTable";
import { SettingsPage } from "../../pages/settings/SettingsPage";
import { now } from "../data";
import { usePaths } from "../routes";
import { DisconnectMenu } from "./DisconnectMenu";
import { appsOf, northwind, type GitHubPending, type GitHubProblem } from "./fixtures";
import { gitHubPaths } from "./paths";
import { problems } from "./problems";

const pendings: Record<GitHubPending, ConnectionTrouble> = {
  repositories: { status: "warning", word: "Not finished" },
  approval: { status: "queued", word: "Waiting for approval" },
};

export function GitHostsPage({ admin, connected = true, pending, problem }: { admin: boolean; connected?: boolean; pending?: GitHubPending; problem?: GitHubProblem }) {
  const { settings } = usePaths();
  const navigate = useNavigate();
  return (
    <SettingsPage section="git" facts={[connectionCount(connected ? 1 : 0)]}>
      {connected ? (
        <ConnectionTable>
          <ConnectionRow
            name={northwind.account}
            to={`${settings}/${pending ? gitHubPaths.connect : gitHubPaths.connection}`}
            provider="GitHub"
            connected={<Time date={northwind.added} now={now} />}
            trouble={pending ? pendings[pending] : problem && problems[problem]}
            menu={
              admin && <DisconnectMenu inRow account={northwind.account} installed={!pending && problem !== "uninstalled"} apps={pending ? 0 : appsOf(northwind).length} />
            }
          />
        </ConnectionTable>
      ) : (
        !admin && (
          <Card>
            <EmptyState icon={BranchIcon} title="No Git hosts connected yet">
              Owners and admins connect the accounts your repositories are in.
            </EmptyState>
          </Card>
        )
      )}
      {admin && (
        <ConnectCard
          title="Connect a Git host"
          options={[{ key: "github", title: "GitHub", about: "Deploys your code on every push." }]}
          onConnect={() => navigate(`${settings}/${gitHubPaths.connect}`)}
        />
      )}
    </SettingsPage>
  );
}
