import { useState } from "react";
import { useNavigate } from "react-router";
import { Alert } from "../../components/Alert";
import { BackLink } from "../../components/BackLink";
import { Button } from "../../components/Button";
import { Card, CardBody } from "../../components/Card";
import { ChoiceCard, ChoiceCardGroup } from "../../components/ChoiceCard";
import { Field } from "../../components/Field";
import { BranchIcon, CommitIcon, ExternalIcon, RepositoryIcon, type Icon } from "../../components/icons";
import { Input } from "../../components/Input";
import { PageHeader } from "../../components/PageHeader";
import { SetupSteps } from "../../components/SetupSteps";
import { StatusLabel } from "../../components/StatusLabel";
import { useToast } from "../../components/Toast";
import { Mono } from "../manage/shell";
import { usePaths } from "../routes";
import { DisconnectMenu } from "./DisconnectMenu";
import { northwind } from "./fixtures";
import { gitHubPaths } from "./paths";

type Owner = "organization" | "personal";

export type ConnectNotice = "expired" | "private-address" | "approval";

const access: { icon: Icon; text: string }[] = [
  { icon: RepositoryIcon, text: "Reads the code of the repositories you choose, but can't change it" },
  { icon: BranchIcon, text: "Hears about pushes, to deploy them" },
  { icon: CommitIcon, text: "Shows each deployment on its commit" },
];

const gitHubLogin = /^[a-z\d](?:[a-z\d]|-(?=[a-z\d])){0,38}$/i;

export function ConnectGitHubPage({ step = 0, notice, initialLogin = "" }: { step?: 0 | 1; notice?: ConnectNotice; initialLogin?: string }) {
  const { settings } = usePaths();
  const navigate = useNavigate();
  const toast = useToast();
  const [current, setCurrent] = useState<number>(step);
  const [owner, setOwner] = useState<Owner>("organization");
  const [login, setLogin] = useState(initialLogin);
  const [error, setError] = useState<string>();
  const account = owner === "organization" ? login.trim() : "marta-reis";

  const waiting = notice === "approval";

  function createApp() {
    if (owner === "organization" && !gitHubLogin.test(login.trim())) {
      setError(login.trim() ? "Use the name as it is in the organization's address on GitHub." : "Enter the organization's name on GitHub.");
      return;
    }
    setCurrent(1);
  }

  function installed() {
    toast.add({ title: "GitHub connected" });
    navigate(`${settings}/${gitHubPaths.connection}`);
  }

  return (
    <>
      <PageHeader
        back={<BackLink to={`${settings}/${gitHubPaths.hosts}`}>Git</BackLink>}
        title="Connect GitHub"
        documentTitle={["Connect GitHub", "Git", "Settings"]}
        actions={current === 1 && <DisconnectMenu account={account} installed={false} />}
        facts={["Two short visits to GitHub, then you're back here"]}
      />
      <div className="mt-6 flex flex-col gap-6">
        {notice === "expired" && current === 0 && (
          <Alert
            status="error"
            title="The app wasn't finished in time"
            action={
              <Button size="sm" icon={ExternalIcon}>
                View apps on GitHub
              </Button>
            }
          >
            GitHub allows an hour. Start again below. If GitHub already lists <Mono>{northwind.appName}</Mono>, delete it there first.
          </Alert>
        )}
        {notice === "private-address" && (
          <Alert status="warning" title="GitHub can't reach this deploykit">
            <Mono>deploykit.home.arpa</Mono> only works inside your network. You can still connect and deploy by hand, but pushes won't deploy until deploykit has a
            public address.
          </Alert>
        )}
        <Card>
          <CardBody className="max-sm:px-4">
            <SetupSteps
              current={current}
              steps={[
                {
                  title: "Create your GitHub app",
                  summary:
                    current > 0 ? (
                      <>
                        <Mono>deploykit-{account}</Mono>, owned by <Mono>{account}</Mono>
                      </>
                    ) : (
                      "It belongs to you, not to deploykit's makers, and only your deploykit holds its key."
                    ),
                  content: (
                    <form
                      noValidate
                      className="flex max-w-xl flex-col gap-4"
                      onSubmit={(e) => {
                        e.preventDefault();
                        createApp();
                      }}
                    >
                      <ChoiceCardGroup label="Where are your repositories?" value={owner} onValueChange={(v) => setOwner(v as Owner)}>
                        <ChoiceCard value="organization" title="In an organization" description="You need to be one of its owners." />
                        <ChoiceCard value="personal" title="In my own account" description="Where you're logged in on GitHub." />
                      </ChoiceCardGroup>
                      {owner === "organization" && (
                        <Field label="Organization" error={error}>
                          <Input
                            id="github-organization"
                            mono
                            prefix="github.com/"
                            placeholder="northwind-dev"
                            autoComplete="off"
                            autoCapitalize="none"
                            spellCheck={false}
                            value={login}
                            onChange={(e) => {
                              setLogin(e.target.value);
                              setError(undefined);
                            }}
                          />
                        </Field>
                      )}
                      <div>
                        <p className="text-ui font-medium">What the app can do</p>
                        <ul className="mt-1.5 flex flex-col gap-1.5">
                          {access.map(({ icon: Glyph, text }) => (
                            <li key={text} className="flex items-start gap-1.5 text-ui">
                              <Glyph aria-hidden className="mt-0.5 size-4 shrink-0 text-muted" />
                              {text}
                            </li>
                          ))}
                        </ul>
                      </div>
                      <div>
                        <Button type="submit" variant="primary" icon={ExternalIcon}>
                          Create app on GitHub
                        </Button>
                      </div>
                    </form>
                  ),
                },
                {
                  title: "Choose its repositories",
                  summary: waiting ? undefined : "Pick the ones you want to deploy. You can add more later.",
                  content:
                    waiting ? (
                      <div className="flex flex-col gap-1">
                        <StatusLabel kind="queued">Waiting for approval</StatusLabel>
                        <p className="max-w-xl text-ui text-muted">
                          GitHub has asked the owners of <Mono>{account}</Mono> to approve the app. You can close this page: the connection finishes once one of them does.
                        </p>
                      </div>
                    ) : (
                      <Button variant="primary" icon={ExternalIcon} onClick={installed}>
                        Choose on GitHub
                      </Button>
                    ),
                },
              ]}
            />
          </CardBody>
        </Card>
      </div>
    </>
  );
}
