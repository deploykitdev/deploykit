import { useState } from "react";
import { Button, IconButton } from "../components/Button";
import { Card, CardBody, CardFooter, CardHeader } from "../components/Card";
import { DeployIcon, MoreIcon, RedeployIcon, TerminalIcon } from "../components/icons";
import { Link } from "../components/Link";
import { StatusLabel } from "../components/StatusLabel";
import { Section, Specimen } from "./Specimen";

function TimedButton({ ms }: { ms: number }) {
  const [busy, setBusy] = useState(false);
  function run() {
    setBusy(true);
    setTimeout(() => setBusy(false), ms);
  }
  return (
    <Button busy={busy} busyLabel="Saving" onClick={run}>
      Save in {ms}ms
    </Button>
  );
}

export default function ButtonsPage() {
  return (
    <>
      <Section title="Button" description="A verb. The variant says how much it matters here: one primary per view.">
        <Specimen name="Primary" caption="one per view">
          <Button variant="primary">Deploy</Button>
        </Specimen>
        <Specimen name="Secondary">
          <Button icon={RedeployIcon}>Redeploy</Button>
        </Specimen>
        <Specimen name="Ghost">
          <Button variant="ghost">Cancel</Button>
        </Specimen>
        <Specimen name="Danger" caption="the trigger">
          <Button variant="danger">Delete server</Button>
        </Specimen>
        <Specimen name="Destructive" caption="confirmation only">
          <Button variant="destructive">Delete server</Button>
        </Specimen>
        <Specimen name="Busy">
          <Button variant="primary" busy>
            Deploying
          </Button>
        </Specimen>
        <Specimen name="Busy, by how long it runs" caption="under 150ms never shows; once shown, 400ms at least">
          <TimedButton ms={50} />
          <TimedButton ms={250} />
          <TimedButton ms={2000} />
        </Specimen>
        <Specimen name="Disabled">
          <Button variant="primary" disabled>
            Deploy
          </Button>
          <Button disabled>Redeploy</Button>
        </Specimen>
        <Specimen name="On a floating layer">
          <div className="flex gap-2 rounded-lg border border-float-line bg-float p-3 shadow-e2">
            <Button floating size="sm">
              View server
            </Button>
            <Button variant="ghost" size="sm">
              Dismiss
            </Button>
          </div>
        </Specimen>
      </Section>
      <Section title="Sizes" description="Padding is tuned per size, not scaled.">
        <Specimen name="Small · 28" caption="in rows and toolbars">
          <Button size="sm">Open build log</Button>
        </Specimen>
        <Specimen name="Medium · 32" caption="the default">
          <Button>Redeploy</Button>
        </Specimen>
        <Specimen name="Large · 36" caption="first run, empty states">
          <Button variant="primary" size="lg" icon={DeployIcon}>
            Deploy
          </Button>
        </Specimen>
      </Section>
      <Section title="IconButton" description="Always named by its label.">
        <Specimen name="Ghost · 32">
          <IconButton icon={MoreIcon} label="More actions" />
        </Specimen>
        <Specimen name="Ghost · 28" caption="in table rows">
          <IconButton icon={TerminalIcon} label="Open terminal" size="sm" />
          <IconButton icon={MoreIcon} label="More actions" size="sm" />
        </Specimen>
        <Specimen name="Secondary · 32">
          <IconButton icon={MoreIcon} label="More actions" variant="secondary" />
        </Specimen>
        <Specimen name="Disabled">
          <IconButton icon={TerminalIcon} label="Open terminal" size="sm" disabled />
        </Specimen>
      </Section>
      <Section title="Link">
        <Specimen name="Inline" caption="inside a sentence">
          <p className="text-ui">
            Missing one? <Link href="#">Change access on GitHub</Link>
          </p>
        </Specimen>
        <Specimen name="Card link" caption="card headers only">
          <Link variant="card" href="#">
            All deployments
          </Link>
        </Specimen>
        <Specimen name="Fix link" caption="a stat past its threshold">
          <Link variant="fix" href="#">
            View disk usage
          </Link>
        </Specimen>
      </Section>
      <Section title="StatusLabel" description="Healthy steps back; problems keep full ink.">
        <Specimen name="Kinds">
          <div className="flex flex-col gap-2">
            <StatusLabel kind="healthy">Healthy</StatusLabel>
            <StatusLabel kind="finished">Replaced</StatusLabel>
            <StatusLabel kind="running">Building</StatusLabel>
            <StatusLabel kind="queued">Queued</StatusLabel>
            <StatusLabel kind="warning">Disk almost full</StatusLabel>
            <StatusLabel kind="error">Failed</StatusLabel>
            <StatusLabel kind="unreachable">Unreachable</StatusLabel>
            <StatusLabel kind="stopped">Cancelled</StatusLabel>
          </div>
        </Specimen>
        <Specimen name="Small" caption="in 12px meta lines">
          <div className="flex flex-col gap-2">
            <StatusLabel kind="warning" size="sm">
              1 warning
            </StatusLabel>
            <StatusLabel kind="healthy" size="sm">
              Healthy
            </StatusLabel>
          </div>
        </Specimen>
      </Section>
      <Section title="Card" description="One subject per card.">
        <Specimen name="Card with a body and footer" wide>
          <Card className="w-[560px]">
            <CardHeader title="Disk">
              <Link variant="card" href="#">
                View disk usage
              </Link>
            </CardHeader>
            <CardBody>
              <p className="text-ui">131 of 160 GB used on fra-web-1. Old releases and build caches take 38 GB.</p>
            </CardBody>
            <CardFooter note="Frees about 38 GB.">
              <Button variant="primary">Clean up</Button>
            </CardFooter>
          </Card>
        </Specimen>
      </Section>
    </>
  );
}
