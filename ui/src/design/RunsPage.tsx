import { BackLink } from "../components/BackLink";
import { Button, IconButton } from "../components/Button";
import { Card, CardBody, CardHeader } from "../components/Card";
import { CopyField } from "../components/CopyField";
import { FilterBar } from "../components/FilterBar";
import { CopyIcon, DeployIcon, ExternalIcon, MoreIcon, RedeployIcon, SearchIcon, TerminalIcon } from "../components/icons";
import { Input } from "../components/Input";
import { LiveSummary, type LiveRun } from "../components/LiveSummary";
import { LogFold, type LogFoldStep } from "../components/LogFold";
import { LogHistogram, type LogBucket } from "../components/LogHistogram";
import { LogLines, type LogLine } from "../components/LogLines";
import { LogTable, type LogRow } from "../components/LogTable";
import { PageHeader } from "../components/PageHeader";
import { Pipeline, type RunStep } from "../components/Pipeline";
import { ServiceStrip, type Service } from "../components/ServiceStrip";
import { SetupSteps } from "../components/SetupSteps";
import { StatusLabel } from "../components/StatusLabel";
import { Switch } from "../components/Switch";
import { Time } from "../components/Time";
import { Timeline } from "../components/Timeline";
import { Section, Specimen } from "./Specimen";

// Every time on this page is fixed, so the specimens read the same any day.
const now = new Date(2026, 11, 16, 13, 0, 0);
const at = (h: number, m: number, s = 0, ms = 0) => new Date(2026, 11, 16, h, m, s, ms);
const mono = (text: string) => <span className="font-mono">{text}</span>;
// Mono in a 14px facts line drops to the 13px Mono role.
const fact = (text: string) => <span className="font-mono text-ui">{text}</span>;

const building: RunStep[] = [
  { name: "Clone", state: "done", seconds: 2 },
  { name: "Install", state: "done", seconds: 19, warnings: 1 },
  { name: "Build", state: "running", seconds: 24, usual: 58 },
  { name: "Upload", state: "waiting", usual: 6 },
  { name: "Activate", state: "waiting", usual: 3 },
  { name: "Health check", state: "waiting", usual: 10 },
];

const passed: RunStep[] = [
  { name: "Clone", state: "done", seconds: 2 },
  { name: "Install", state: "done", seconds: 18, warnings: 1 },
  { name: "Build", state: "done", seconds: 57 },
  { name: "Upload", state: "done", seconds: 5 },
  { name: "Activate", state: "done", seconds: 3 },
  { name: "Health check", state: "done", seconds: 9 },
];

const failed: RunStep[] = [
  { name: "Clone", state: "done", seconds: 1, summary: <>Cloned {mono("main")} at {mono("5e8d2a7")}.</> },
  { name: "Install", state: "done", seconds: 12, summary: "Installed 486 packages from the lockfile." },
  {
    name: "Build",
    state: "failed",
    seconds: 51,
    usual: 72,
    summary: (
      <>
        Build failed at {mono("pnpm run build")}: top-level await is not available in the configured target. The previous deployment is still live.
        Nothing changed for visitors.
      </>
    ),
  },
  { name: "Upload", state: "notrun" },
  { name: "Activate", state: "notrun" },
  { name: "Health check", state: "notrun" },
];

const run218: LiveRun = {
  to: "/design/runs",
  number: 218,
  title: "Add gift card redemption to checkout",
  steps: building,
  seconds: 45,
  left: 53,
};

const viteBuild: LogLine[] = [
  { time: at(12, 58, 23), tone: "command", text: "pnpm run build" },
  { time: at(12, 58, 24), tone: "dim", text: "> storefront@4.12.0 build /srv/deploykit/builds/storefront-218" },
  { time: at(12, 58, 24), tone: "dim", text: "> vite build" },
  { time: at(12, 58, 25), text: "vite v7.0.4 building for production..." },
  { time: at(12, 58, 31), tone: "dim", text: "transforming (1284) src/checkout/GiftCardField.tsx" },
  { time: at(12, 58, 38), text: "✓ 1612 modules transformed." },
  { time: at(12, 58, 39), tone: "dim", text: "rendering chunks (14)..." },
  { time: at(12, 58, 41), tone: "dim", text: "computing gzip size (9)..." },
  { time: at(12, 58, 42), tone: "dim", text: "dist/index.html                       0.92 kB │ gzip:   0.48 kB" },
  { time: at(12, 58, 42), tone: "dim", text: "dist/assets/index-DiwrgTda.css       48.61 kB │ gzip:   9.13 kB" },
  { time: at(12, 58, 42), tone: "dim", text: "dist/assets/checkout-B7xK2pQe.js    212.40 kB │ gzip:  64.02 kB" },
  { time: at(12, 58, 43), tone: "dim", text: "dist/assets/index-Cq3mN8vR.js       614.77 kB │ gzip: 189.55 kB" },
  { time: at(12, 58, 43), tone: "warning", text: "(!) Some chunks are larger than 500 kB after minification. Consider using dynamic import() to code-split the application." },
];

const failedBuild: LogLine[] = [
  { time: at(11, 42, 14), tone: "command", text: "pnpm run build" },
  { time: at(11, 42, 15), tone: "dim", text: "> reports@2.3.0 build /srv/deploykit/builds/reports-31" },
  { time: at(11, 42, 15), tone: "dim", text: "> vite build" },
  { time: at(11, 42, 16), text: "vite v7.0.4 building for production..." },
  { time: at(11, 42, 59), tone: "dim", text: "transforming (412) src/charts/RevenueChart.tsx" },
  { time: at(11, 43, 4), tone: "error", text: "✗ Build failed in 48.21s" },
  { time: at(11, 43, 4), tone: "error", text: "error during build:" },
  {
    time: at(11, 43, 4),
    tone: "error",
    text: 'src/charts/legacy.ts:14:7: ERROR: Top-level await is not available in the configured target environment ("chrome107", "edge107", "firefox104", "safari16")',
  },
  { time: at(11, 43, 5), tone: "error", text: " ELIFECYCLE  Command failed with exit code 1." },
  { time: at(11, 43, 5), tone: "status", text: "Build failed. The previous deployment is still live." },
];

const installTail: LogLine[] = [
  { time: at(12, 51, 40), tone: "status", text: "Installing node 22.12.0" },
  { time: at(12, 51, 41), tone: "command", text: "apt-get install -y nodejs" },
  { time: at(12, 51, 44), tone: "dim", text: "Reading package lists... Done" },
  { time: at(12, 51, 46), tone: "dim", text: "Unpacking nodejs (22.12.0-1nodesource1) ..." },
  { time: at(12, 51, 52), text: "Setting up nodejs (22.12.0-1nodesource1) ..." },
];

const services: Service[] = [
  { name: "nginx", version: "1.26", state: "done" },
  { name: "php-fpm", version: "8.4", state: "done" },
  { name: "node", version: "22.12", state: "running" },
  { name: "postgres", version: "17.2", state: "waiting" },
  { name: "redis", version: "7.4", state: "waiting" },
  { name: "supervisor", version: "4.2", state: "waiting" },
  { name: "certbot", version: "3.0", state: "waiting" },
];

const setup: RunStep[] = [
  { name: "Connect over SSH", state: "done", seconds: 3, summary: <>Connected to {mono("203.0.113.25")} as {mono("root")}.</> },
  {
    name: "Install services",
    state: "running",
    seconds: 72,
    usual: 180,
    detail: (
      <ServiceStrip services={services}>
        <LogLines lines={installTail} live aria-label="Install services log" />
      </ServiceStrip>
    ),
  },
  { name: "Close the firewall", state: "waiting", usual: 4, summary: "Only ports 22, 80 and 443 stay open." },
];

const fold218: LogFoldStep[] = [
  {
    ...building[0],
    lines: [
      { time: at(12, 57, 58), tone: "status", text: "Cloning heyjorge/storefront at a41f9c2" },
      { time: at(12, 58, 0), text: "Cloned main in 1.8s" },
    ],
  },
  {
    ...building[1],
    lineCount: 214,
    lines: [
      { time: at(12, 58, 1), tone: "command", text: "pnpm install --frozen-lockfile" },
      { time: at(12, 58, 18), tone: "warning", text: " WARN  deprecated inflight@1.0.6: This module is not supported, and leaks memory." },
      { time: at(12, 58, 20), text: "Done in 18.7s" },
    ],
  },
  { ...building[2], lineCount: 13, lines: viteBuild },
  { ...building[3], lines: [] },
  { ...building[4], lines: [] },
  { ...building[5], lines: [] },
];

const fold31: LogFoldStep[] = [
  { ...failed[0], lines: [{ time: at(11, 42, 1), text: "Cloned main in 0.9s" }] },
  { ...failed[1], lineCount: 188, lines: [{ time: at(11, 42, 13), text: "Done in 11.6s" }] },
  { ...failed[2], lines: failedBuild },
  { ...failed[3], lines: [] },
  { ...failed[4], lines: [] },
  { ...failed[5], lines: [] },
];

// Lines per minute from 12:00 to 12:59: steady traffic, a peak at 12:41
// and the Stripe timeouts around it.
const buckets: LogBucket[] = Array.from({ length: 60 }, (_, m) => {
  const wave = 420 + Math.round(140 * Math.sin(m / 6) + 60 * Math.sin(m * 1.7));
  const lines = m === 41 ? 1284 : m >= 39 && m <= 44 ? wave + 380 : wave;
  const errors = m >= 40 && m <= 44 ? [6, 23, 17, 9, 4][m - 40] : m % 13 === 5 ? 1 : 0;
  return { time: at(12, m), lines, errors };
});

const stripeTimeout: LogRow = {
  id: "l2",
  time: at(12, 58, 4, 118),
  level: "error",
  host: "fra-web-2",
  source: "app",
  message: "Stripe request timed out after 30000 ms: POST /v1/payment_intents",
  trace: [
    "StripeConnectionError: Request to Stripe timed out after 30000 ms",
    "    at RequestSender._request (node_modules/stripe/cjs/RequestSender.js:226:23)",
    "    at async createPaymentIntent (src/checkout/payments.ts:48:18)",
    "    at async redeemGiftCard (src/checkout/giftCards.ts:112:5)",
    "    at async POST /checkout/redeem (src/routes/checkout.ts:67:3)",
  ],
  request: [
    { label: "Path", value: "POST /checkout/redeem" },
    { label: "Status", value: "504" },
    { label: "Duration", value: "30,012 ms" },
    { label: "Request ID", value: "req_7Hq2Lx9vPm4K" },
    { label: "Client", value: "203.0.113.42" },
    { label: "Deployment", value: "#217 · 9c03e1b" },
  ],
};

const runtime: LogRow[] = [
  { id: "l1", time: at(12, 58, 4, 312), level: "info", host: "fra-web-1", source: "nginx", message: '203.0.113.42 "GET /products/linen-shirt HTTP/2.0" 200 18ms' },
  stripeTimeout,
  { id: "l3", time: at(12, 58, 3, 977), level: "warning", host: "fra-web-2", source: "app", message: "Slow query took 1,204 ms: SELECT * FROM gift_cards WHERE code = $1" },
  { id: "l4", time: at(12, 58, 3, 604), level: "info", host: "fra-web-1", source: "app", message: "Order 10482 confirmed: 2 items, €84.00" },
  { id: "l5", time: at(12, 58, 3, 511), level: "info", host: "fra-web-2", source: "nginx", message: '203.0.113.42 "POST /checkout/redeem HTTP/2.0" 504 30012ms' },
  { id: "l6", time: at(12, 58, 2, 880), level: "debug", host: "fra-web-1", source: "app", message: "Cache hit: product:linen-shirt" },
  { id: "l7", time: at(12, 58, 2, 415), level: "info", host: "fra-web-1", source: "nginx", message: '198.51.100.7 "GET /cart HTTP/2.0" 200 42ms' },
  { id: "l8", time: at(12, 58, 1, 203), level: "warning", host: "fra-web-1", source: "app", message: "Retrying Stripe request, attempt 2 of 3" },
  { id: "l9", time: at(12, 58, 0, 776), level: "info", host: "fra-web-1", source: "nginx", message: '198.51.100.7 "GET /assets/index-DiwrgTda.css HTTP/2.0" 200 3ms' },
];

const more = <IconButton icon={MoreIcon} label="More actions" variant="secondary" />;

function LogCardHeader({ title }: { title: string }) {
  return (
    <CardHeader title={title} className="pr-3">
      <IconButton icon={SearchIcon} label="Search the log" />
      <IconButton icon={CopyIcon} label="Copy the log" />
      <IconButton icon={ExternalIcon} label="Open the raw log" />
    </CardHeader>
  );
}

function LogFilters() {
  return (
    <FilterBar search={<Input icon={SearchIcon} placeholder="Search logs" aria-label="Search logs" />} end={<Switch label="Live tail" defaultChecked />} />
  );
}

export default function RunsPage() {
  return (
    <>
      <Section title="PageHeader" description="On the page colour. Title and state, one line of facts, actions on the right: secondary, primary, then ⋯.">
        <Specimen name="Run in progress" caption="its live action, Cancel, is the only labelled one" wide>
          <PageHeader
            className="w-full"
            back={<BackLink to="/design/runs">Deployments</BackLink>}
            title="Add gift card redemption to checkout"
            status={<StatusLabel kind="running">Building</StatusLabel>}
            facts={[fact("storefront"), "#218", "Marta Reis", fact("main"), fact("a41f9c2"), <>Started <Time date={at(12, 57, 58)} now={now} /></>]}
            actions={
              <>
                <Button>Cancel</Button>
                {more}
              </>
            }
          />
        </Specimen>
        <Specimen name="Site" caption="a mono title for site and server names" wide>
          <PageHeader
            className="w-full"
            title="storefront"
            mono
            status={<StatusLabel kind="healthy">Live</StatusLabel>}
            facts={["shop.example.com", fact("fra-web-1, fra-web-2"), fact("main")]}
            actions={
              <>
                <Button icon={RedeployIcon}>Redeploy</Button>
                <Button variant="primary" icon={DeployIcon}>
                  Deploy
                </Button>
                {more}
              </>
            }
          />
        </Specimen>
        <Specimen name="Failed run" wide>
          <PageHeader
            className="w-full"
            back={<BackLink to="/design/runs">Deployments</BackLink>}
            title="Upgrade to Vite 7"
            status={<StatusLabel kind="error">Failed</StatusLabel>}
            facts={[fact("reports"), "#31", "Tomás Silva", fact("main"), fact("5e8d2a7"), "Failed after 1m 4s"]}
            actions={
              <>
                <Button variant="primary" icon={RedeployIcon}>
                  Redeploy
                </Button>
                {more}
              </>
            }
          />
        </Specimen>
        <Specimen name="Server" wide>
          <PageHeader
            className="w-full"
            title="fra-web-1"
            mono
            status={<StatusLabel kind="healthy">Healthy</StatusLabel>}
            facts={[fact("203.0.113.24"), "Hetzner CX32", "Falkenstein", "Ubuntu 24.04"]}
            actions={
              <>
                <Button icon={TerminalIcon}>Open terminal</Button>
                {more}
              </>
            }
          />
        </Specimen>
      </Section>

      <Section title="LiveSummary" description="The top of a site: what is live, two health facts, and the run in progress or the last deployment.">
        <Specimen name="Run in progress" caption="the run is one link to its page" wide>
          <LiveSummary
            className="w-full"
            since={at(9, 12)}
            now={now}
            commit="Show delivery estimates on product pages"
            meta={[mono("9c03e1b"), "Marta Reis", mono("main")]}
            health={[
              { label: "Health check", value: <StatusLabel kind="healthy">Passing</StatusLabel> },
              { label: "Errors, last hour", value: "0.02%" },
            ]}
            run={run218}
          />
        </Specimen>
        <Specimen name="Narrower" caption="760px: the health facts stack in one column" wide>
          <LiveSummary
            className="w-[760px]"
            since={at(9, 12)}
            now={now}
            commit="Show delivery estimates on product pages"
            meta={[mono("9c03e1b"), "Marta Reis", mono("main")]}
            health={[
              { label: "Health check", value: <StatusLabel kind="healthy">Passing</StatusLabel> },
              { label: "Errors, last hour", value: "0.02%" },
            ]}
            run={run218}
          />
        </Specimen>
        <Specimen name="Narrow" caption="420px: the columns stack, the health facts share a row" wide>
          <LiveSummary
            className="w-[420px]"
            since={at(9, 12)}
            now={now}
            commit="Show delivery estimates on product pages"
            meta={[mono("9c03e1b"), "Marta Reis", mono("main")]}
            health={[
              { label: "Health check", value: <StatusLabel kind="healthy">Passing</StatusLabel> },
              { label: "Errors, last hour", value: "0.02%" },
            ]}
            run={run218}
          />
        </Specimen>
        <Specimen name="Nothing running" wide>
          <LiveSummary
            className="w-full"
            since={at(9, 12)}
            now={now}
            commit="Show delivery estimates on product pages"
            meta={[mono("9c03e1b"), "Marta Reis", mono("main")]}
            health={[
              { label: "Health check", value: <StatusLabel kind="healthy">Passing</StatusLabel> },
              { label: "Errors, last hour", value: "0.02%" },
            ]}
            lastDeployed={at(9, 12)}
          />
        </Specimen>
      </Section>

      <Section title="Pipeline" description="A run with few, known steps, left to right. Bars fill with --data, never green; the check carries success.">
        <Specimen name="Running" caption="storefront #218: Build at 24s of a usual 58s" wide>
          <Card className="w-full">
            <CardBody>
              <Pipeline steps={building} />
            </CardBody>
          </Card>
        </Specimen>
        <Specimen name="Passed with a warning" caption="storefront #217: Install keeps its check and adds the warning" wide>
          <Card className="w-full">
            <CardBody>
              <Pipeline steps={passed} />
            </CardBody>
          </Card>
        </Specimen>
        <Specimen name="Failed" caption="reports #31: the failed step fills --error to where it stopped and opens its log" wide>
          <Card className="w-full">
            <CardBody>
              <Pipeline steps={failed} />
            </CardBody>
            <LogLines lines={failedBuild.slice(-5)} className="rounded-b-[7px] border-t border-line" />
          </Card>
        </Specimen>
      </Section>

      <Section title="Timeline" description="The same steps top to bottom, when each needs a sentence or holds a log tail.">
        <Specimen name="Server setup" caption="fra-web-2: the running step holds a ServiceStrip and its log tail" wide>
          <Card className="w-full">
            <CardHeader title={<>Setting up {mono("fra-web-2")}</>}>1m 15s so far</CardHeader>
            <CardBody>
              <Timeline steps={setup} />
            </CardBody>
          </Card>
        </Specimen>
        <Specimen name="Failed" caption="says what happened and that nothing changed" wide>
          <Card className="w-full">
            <CardBody>
              <Timeline steps={failed} />
            </CardBody>
          </Card>
        </Specimen>
      </Section>

      <Section title="ServiceStrip" description="Inside a setup step that installs several things: 40px cells, four to a row.">
        <Specimen name="Installing" caption="done, current and waiting; a log tail joins its bottom edge" wide>
          <ServiceStrip services={services} className="w-full bg-surface">
            <LogLines lines={installTail} live aria-label="Install services log" />
          </ServiceStrip>
        </Specimen>
        <Specimen name="Done" wide>
          <ServiceStrip className="w-full" services={services.slice(0, 4).map((s) => ({ ...s, state: "done" }))} />
        </Specimen>
      </Section>

      <Section title="LogLines" description="Mono 12/20 on --inset, everywhere a log appears. Tones replace ANSI colours.">
        <Specimen name="Live build output" caption="dim lines and $ commands in --muted, ANSI yellow in --warning-fg, the cursor while live" wide>
          <Card className="w-full overflow-hidden">
            <LogLines lines={viteBuild} live aria-label="Build log" />
          </Card>
        </Specimen>
        <Specimen name="Failed build" caption="ANSI red takes the whole line onto --error-tint; deploykit's own line in --muted" wide>
          <Card className="w-full overflow-hidden">
            <LogLines lines={failedBuild} />
          </Card>
        </Specimen>
      </Section>

      <Section title="LogFold" description="A run's log folded by step, in a card. The running step stays open and follows; a failed one opens on its own.">
        <Specimen name="Running" caption="storefront #218: Build open and following" wide>
          <Card className="w-full">
            <LogCardHeader title="Build log" />
            <LogFold steps={fold218} />
          </Card>
        </Specimen>
        <Specimen name="Failed" caption="reports #31: Build opened on its own, scrolled to the error" wide>
          <Card className="w-full">
            <LogCardHeader title="Build log" />
            <LogFold steps={fold31} />
          </Card>
        </Specimen>
      </Section>

      <Section title="LogHistogram" description="Lines per minute above the log table: all lines on top, errors on their own baseline below.">
        <Specimen name="Last hour" caption="storefront, 12:00 to 12:59: the peak at 12:41 with the Stripe timeouts" wide>
          <Card className="w-full">
            <CardBody>
              <LogHistogram buckets={buckets} />
            </CardBody>
          </Card>
        </Specimen>
      </Section>

      <Section title="LogTable" description="Runtime logs in 32px mono rows, newest first. Every level keeps its 14px icon slot.">
        <Specimen name="Live tail" wide>
          <div className="w-full">
            <LogFilters />
            <Card>
              <CardBody>
                <LogHistogram buckets={buckets} />
              </CardBody>
              <LogTable rows={runtime} live className="border-t border-line" />
            </Card>
          </div>
        </Specimen>
        <Specimen name="Open row" caption="opening a row pauses the tail; the strip says so, with how many lines wait" wide>
          <div className="w-full">
            <LogFilters />
            <Card>
              <LogTable rows={runtime} live defaultOpenId="l2" waiting={12} />
            </Card>
          </div>
        </Specimen>
      </Section>

      <Section title="SetupSteps" description="Numbered because the order matters. The current step is open and holds its own controls.">
        <Specimen name="In progress" caption="done steps swap the number for a check; steps to come are --muted" wide>
          <Card className="w-full">
            <CardBody>
              <SetupSteps
                current={1}
                steps={[
                  { title: "Create the server", summary: <>{mono("fra-web-2")}, a Hetzner CX32 in Falkenstein.</> },
                  {
                    title: "Add deploykit's SSH key",
                    summary: <>Add this key to {mono("root")}'s {mono("authorized_keys")}, so deploykit can connect.</>,
                    content: (
                      <div className="flex max-w-xl flex-col gap-4">
                        <CopyField
                          value="ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIK3vYq8xN2pL7mRf0Tg4wZbE9hJc6sUaV1oDiQyX5nM deploykit"
                          copyLabel="Copy SSH key"
                          aria-label="deploykit's public SSH key"
                        />
                        <div>
                          <Button variant="primary">Check connection</Button>
                        </div>
                      </div>
                    ),
                  },
                  { title: "Install services", summary: "nginx, PHP, Node.js and PostgreSQL. About 3 minutes." },
                  { title: "Close the firewall" },
                ]}
              />
            </CardBody>
          </Card>
        </Specimen>
      </Section>
    </>
  );
}
