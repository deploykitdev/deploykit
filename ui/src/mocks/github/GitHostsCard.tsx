import { useNavigate } from "react-router";
import { AppLogo } from "../../components/AppLogo";
import { Button } from "../../components/Button";
import { Card, CardHeader } from "../../components/Card";
import { RowTitle } from "../../components/DataTable";
import { Link } from "../../components/Link";
import { MockedBadge } from "../../components/Mocked";
import { StatusLabel } from "../../components/StatusLabel";
import { usePaths } from "../routes";
import { Mono } from "../manage/shell";
import { northwind } from "./fixtures";
import { gitHubPaths } from "./paths";

export function GitHostsCard({ admin, connected = true }: { admin: boolean; connected?: boolean }) {
  const { settings } = usePaths();
  const navigate = useNavigate();
  const repositories = northwind.repositories.length;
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
          <li className="flex min-h-14 items-center gap-3 border-line px-4 py-2 sm:px-5 [&+&]:border-t">
            <AppLogo name="GitHub" />
            <RowTitle
              title={
                <Link to={`${settings}/${gitHubPaths.connection}`}>
                  <Mono>{northwind.account}</Mono>
                </Link>
              }
              meta={["GitHub", `${repositories} repositories`]}
              className="flex-1"
            />
            <StatusLabel kind="healthy">Connected</StatusLabel>
          </li>
        )}
        {admin ? (
          <li className="flex min-h-14 items-center gap-3 border-line px-4 py-2 sm:px-5 [&+&]:border-t">
            <AppLogo name="GitHub" />
            <RowTitle title={connected ? "Another GitHub account" : "GitHub"} meta={["Deploys your own repositories on every push."]} className="flex-1" />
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
