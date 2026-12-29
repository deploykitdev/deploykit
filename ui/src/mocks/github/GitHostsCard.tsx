import { Link as RouterLink, useNavigate } from "react-router";
import { AppLogo } from "../../components/AppLogo";
import { Button } from "../../components/Button";
import { Card, CardHeader } from "../../components/Card";
import { RowTitle } from "../../components/DataTable";
import { OpenIcon } from "../../components/icons";
import { MockedBadge } from "../../components/Mocked";
import { StatusLabel, type StatusKind } from "../../components/StatusLabel";
import { usePaths } from "../routes";
import { northwind, type GitHubPending, type GitHubProblem } from "./fixtures";
import { gitHubPaths } from "./paths";
import { problems } from "./problems";

const pendings: Record<GitHubPending, { status: StatusKind; word: string }> = {
  repositories: { status: "warning", word: "Not finished" },
  approval: { status: "queued", word: "Waiting for approval" },
};

export function GitHostsCard({ admin, connected = true, pending, problem }: { admin: boolean; connected?: boolean; pending?: GitHubPending; problem?: GitHubProblem }) {
  const { settings } = usePaths();
  const navigate = useNavigate();
  const { status, word } = pending ? pendings[pending] : problem ? problems[problem] : { status: "healthy" as const, word: "Connected" };
  return (
    <Card>
      <CardHeader
        title={
          <span className="flex items-center gap-3">
            Git hosts
            <span className="flex font-normal">
              <MockedBadge />
            </span>
          </span>
        }
      />
      <ul>
        {connected && (
          <li>
            <RouterLink
              to={`${settings}/${pending ? gitHubPaths.connect : gitHubPaths.connection}`}
              className="flex min-h-14 items-center gap-3 px-4 py-2 transition-colors duration-100 ease-out hover:bg-row-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus sm:px-5"
            >
              <AppLogo name="GitHub" />
              <RowTitle mono title={northwind.account} meta={["GitHub", !pending && `${northwind.repositories.length} repositories`].filter(Boolean)} className="flex-1" />
              <StatusLabel kind={status}>{word}</StatusLabel>
              <OpenIcon aria-hidden className="size-3.5 shrink-0 text-muted" />
            </RouterLink>
          </li>
        )}
        {admin ? (
          <li className="flex min-h-14 items-center gap-3 border-line px-4 py-2 not-first:border-t sm:px-5">
            <AppLogo name="GitHub" />
            <RowTitle title={connected ? "Another GitHub account" : "GitHub"} meta={["Deploys your code on every push."]} className="flex-1" />
            <Button size="sm" aria-label="Connect GitHub" onClick={() => navigate(`${settings}/${gitHubPaths.connect}`)}>
              Connect
            </Button>
          </li>
        ) : (
          !connected && <li className="px-4 py-4 text-ui text-muted sm:px-5">Owners and admins connect the accounts your repositories are in.</li>
        )}
      </ul>
    </Card>
  );
}
