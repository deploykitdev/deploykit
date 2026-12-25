import { Avatar } from "../components/Avatar";
import { Badge } from "../components/Badge";
import { Button } from "../components/Button";
import { Card, CardFooter, CardHeader } from "../components/Card";
import { Code } from "../components/Code";
import { CodeBlock } from "../components/CodeBlock";
import { ActionCell, ActionHeader, Cell, DataTable, HeaderCell, Row, RowTitle, TableBody, TableHead } from "../components/DataTable";
import { EmptyState } from "../components/EmptyState";
import { AddIcon, BranchIcon, IncreaseIcon, QueuedIcon, ServerIcon, SuccessIcon } from "../components/icons";
import { Kbd } from "../components/Kbd";
import { CapacityBar } from "../components/CapacityBar";
import { Link } from "../components/Link";
import { Meter } from "../components/Meter";
import { Sparkline } from "../components/Sparkline";
import { Stat, StatRow } from "../components/Stat";
import { StatusLabel, type StatusKind } from "../components/StatusLabel";
import { Tooltip } from "../components/Tooltip";
import { portrait } from "./portrait";
import { hourTitles } from "./hours";
import { Section, Specimen } from "./Specimen";

const requests = { titles: hourTitles, format: (v: number) => `${v.toLocaleString("en-GB")} a minute`, data: [820, 860, 790, 910, 1040, 1180, 1320, 1290, 1210, 1260, 1380, 1420, 1350, 1240, 1190, 1230, 1300, 1270, 1180, 1100, 990, 940, 900, 880] };
const p95 = { titles: hourTitles, format: (v: number) => `${v} ms`, data: [142, 150, 138, 161, 170, 168, 176, 190, 214, 236, 228, 205, 188, 182, 179, 186, 192, 198, 207, 219, 201, 189, 184, 182] };
const errors = { titles: hourTitles, format: (v: number) => `${v}%`, data: [0.3, 0.2, 0.4, 0.3, 0.5, 0.4, 0.3, 0.6, 0.5, 0.4, 0.4, 0.3, 0.5, 0.4, 0.3, 0.4, 0.5, 0.4, 0.3, 0.4, 0.4, 0.5, 0.4, 0.4] };
const cpu = { titles: hourTitles, format: (v: number) => `${v}%`, data: [12, 14, 13, 18, 22, 31, 44, 52, 61, 58, 49, 42, 38, 36, 41, 47, 55, 64, 59, 48, 37, 29, 22, 18] };
const flat = { titles: hourTitles, format: (v: number) => `${v}%`, data: Array.from({ length: 24 }, () => 41) };

type Server = {
  name: string;
  meta: string[];
  status: StatusKind;
  word: string;
  cpu: number | null;
  memory: number | null;
  disk: number | null;
  sites: number;
};

const servers: Server[] = [
  { name: "fra-web-1", meta: ["Hetzner", "Falkenstein", "203.0.113.42"], status: "healthy", word: "Healthy", cpu: 38, memory: 61, disk: 44, sites: 3 },
  { name: "fra-web-2", meta: ["Hetzner", "Falkenstein", "203.0.113.57"], status: "warning", word: "Disk almost full", cpu: 22, memory: 54, disk: 86, sites: 2 },
  { name: "nyc-db-1", meta: ["DigitalOcean", "New York", "198.51.100.12"], status: "unreachable", word: "Unreachable since 12:41", cpu: null, memory: null, disk: null, sites: 1 },
  { name: "nyc-web-1", meta: ["DigitalOcean", "New York", "198.51.100.30"], status: "running", word: "Provisioning", cpu: null, memory: null, disk: null, sites: 0 },
];

type Deployment = {
  status: StatusKind;
  word: string;
  title: string;
  site: string;
  branch: string;
  commit: string;
  author: string;
  env: string;
  duration: string;
  started: string;
  full: string;
  iso: string;
};

const deployments: Deployment[] = [
  { status: "running", word: "Building", title: "Add gift card redemption to checkout", site: "storefront #218", branch: "main", commit: "a41c9e2", author: "Marta Reis", env: "Production", duration: "1m 12s so far", started: "12:58", full: "Wed 16 Dec 2026, 12:58:04 CET", iso: "2026-12-16T12:58:04+01:00" },
  { status: "healthy", word: "Live", title: "Cache product images at the edge", site: "storefront #217", branch: "main", commit: "9be03f1", author: "Tomás Silva", env: "Production", duration: "1m 42s", started: "Yesterday 17:20", full: "Tue 15 Dec 2026, 17:20:41 CET", iso: "2026-12-15T17:20:41+01:00" },
  { status: "error", word: "Failed", title: "Upgrade to Node 24", site: "storefront #216", branch: "node-24", commit: "c7d1a58", author: "Marta Reis", env: "Preview", duration: "48s", started: "Mon 17:20", full: "Mon 14 Dec 2026, 17:20:09 CET", iso: "2026-12-14T17:20:09+01:00" },
  { status: "finished", word: "Replaced", title: "Fix VAT rounding on invoices", site: "billing #94", branch: "main", commit: "3f9c2ab", author: "Ana Costa", env: "Production", duration: "2m 4s", started: "2 Dec", full: "Wed 2 Dec 2026, 10:04:52 CET", iso: "2026-12-02T10:04:52+01:00" },
];

function ServerRows({ hovered, selected }: { hovered?: string; selected?: string }) {
  return (
    <DataTable aria-label="Servers">
      <TableHead>
        <HeaderCell className="w-48">Status</HeaderCell>
        <HeaderCell>Server</HeaderCell>
        <HeaderCell className="w-[84px]">CPU</HeaderCell>
        <HeaderCell className="w-[84px]">Memory</HeaderCell>
        <HeaderCell className="w-[84px]">Disk</HeaderCell>
        <HeaderCell align="right" className="w-16">
          Sites
        </HeaderCell>
        <ActionHeader />
      </TableHead>
      <TableBody>
        {servers.map((s) => (
          <Row key={s.name} rich selected={s.name === selected} className={s.name === hovered ? "bg-row-hover" : undefined}>
            <Cell>
              <StatusLabel kind={s.status}>{s.word}</StatusLabel>
            </Cell>
            <Cell>
              <RowTitle mono title={s.name} meta={s.meta} />
            </Cell>
            <Cell>
              <Meter label="CPU" value={s.cpu} />
            </Cell>
            <Cell>
              <Meter label="Memory" value={s.memory} />
            </Cell>
            <Cell>
              <Meter label="Disk" value={s.disk} />
            </Cell>
            <Cell align="right">{s.sites}</Cell>
            <ActionCell label={`More actions for ${s.name}`} />
          </Row>
        ))}
      </TableBody>
    </DataTable>
  );
}

export default function DataPage() {
  return (
    <>
      <Section title="StatusLabel" description="The one way to show a state. Full set on Buttons and links.">
        <Specimen name="In a row" caption="healthy steps back, problems keep full ink">
          <div className="flex gap-6">
            <StatusLabel kind="healthy">Healthy</StatusLabel>
            <StatusLabel kind="warning">Disk almost full</StatusLabel>
            <StatusLabel kind="unreachable">Unreachable</StatusLabel>
          </div>
        </Specimen>
      </Section>

      <Section title="Badge" description="An attribute: environment, branch, expiry. Never a state.">
        <Specimen name="Environment" caption="outline with a dot; the dot means environment">
          <Badge tone="environment">Production</Badge>
          <Badge tone="environment">Preview</Badge>
        </Specimen>
        <Specimen name="Neutral" caption="fills --inset, with a --line edge">
          <Badge icon={BranchIcon} className="font-mono">
            main
          </Badge>
          <Badge>Hetzner</Badge>
        </Specimen>
        <Specimen name="Success">
          <Badge tone="success" icon={SuccessIcon}>
            Verified
          </Badge>
        </Specimen>
        <Specimen name="Warning">
          <Badge tone="warning" icon={QueuedIcon}>
            Expires in 12 days
          </Badge>
        </Specimen>
        <Specimen name="Error">
          <Badge tone="error">Expired 2 Dec</Badge>
        </Specimen>
      </Section>

      <Section title="Meter" description="--data on a --control track, amber from the threshold (80% by default).">
        <Specimen name="Table · 72" caption="38%">
          <Meter label="CPU" value={38} />
        </Specimen>
        <Specimen name="Past the threshold" caption="the fill turns amber, the number keeps full ink">
          <Meter label="Disk" value={86} />
        </Specimen>
        <Specimen name="No metrics" caption="a dash over an empty track">
          <Meter label="CPU" value={null} />
        </Specimen>
        <Specimen name="Meter row · 80" caption="in fixed 80px columns">
          <div className="flex gap-3">
            <Meter size="row" label="CPU" value={12} />
            <Meter size="row" label="Memory" value={47} />
            <Meter size="row" label="Disk" value={82} />
          </div>
        </Specimen>
        <Specimen name="Custom threshold" caption="memory warns from 90%">
          <Meter label="Memory" value={86} threshold={90} />
        </Specimen>
      </Section>

      <Section title="Sparkline" description="A 1.5px --data line on a fitted domain, over a --line baseline.">
        <Specimen name="Plain" caption="requests per minute, last 24 hours">
          <Sparkline {...requests} label="Requests per minute over the last 24 hours, from 790 to 1,420" />
        </Specimen>
        <Specimen name="With a threshold" caption="dashed, labelled; the line turns amber above it">
          <Sparkline {...p95} threshold={{ value: 200, label: "200 ms" }} label="p95 response time over the last 24 hours, above 200 ms twice" />
        </Specimen>
        <Specimen name="Threshold out of range" caption="the domain stretches to keep the rule in view">
          <Sparkline {...cpu} threshold={{ value: 80, label: "80%" }} label="CPU over the last 24 hours, peaking at 64%" />
        </Specimen>
        <Specimen name="Hovered" caption="a dashed rule and a dot at the point; the tooltip opens under the line">
          <Sparkline {...p95} threshold={{ value: 200, label: "200 ms" }} active={9} className="mb-12" label="p95 response time over the last 24 hours, 236 ms at 09:00" />
        </Specimen>
        <Specimen name="Flat" caption="a constant series sits mid-height">
          <Sparkline {...flat} label="Memory over the last 24 hours, steady at 41%" />
        </Specimen>
      </Section>

      <Section title="CapacityBar" description="A total with room left in it, under a Stat. Rates take a Sparkline, amounts take this.">
        <Specimen name="Used and promised" caption="5.1 GB used, 6.8 GB promised, of 8 GB">
          <CapacityBar used={64} promised={85} label="5.1 of 8 GB used, 6.8 GB promised" className="w-60" />
        </Specimen>
        <Specimen name="Past its threshold" caption="131 of 160 GB">
          <CapacityBar used={82} label="131 of 160 GB used" className="w-60" />
        </Specimen>
      </Section>

      <Section title="Stat" description="The value is the loudest thing; a problem colours only the comparison's icon.">
        <Specimen name="Stat row of four" caption="columns split by --line" wide>
          <Card className="grid w-full grid-cols-4 divide-x divide-line">
            <Stat label="Requests" value="1.2" unit="M" comparison={{ text: "Down 4%" }} period="Last 7 days" />
            <Stat
              label="p95 response"
              value="236"
              unit="ms"
              comparison={{ text: "Up 38%", icon: IncreaseIcon, status: "warning" }}
              period="Last 24 hours"
              fix={
                <Link variant="fix" href="#">
                  View paths
                </Link>
              }
            />
            <Stat label="Error rate" value="0.4%" comparison={{ text: "Same as last week" }} period="Last 7 days" />
            <Stat label="Deployments" value="14" period="Since 4 Nov" />
          </Card>
        </Specimen>
        <Specimen name="Without history" caption="the second line says what the number covers">
          <Card className="w-60">
            <Stat label="Deployments" value="14" period="2 failed" />
          </Card>
        </Specimen>
        <Specimen name="Error comparison">
          <Card className="w-60">
            <Stat label="Failed health checks" value="6" comparison={{ text: "Up from 0", icon: IncreaseIcon, status: "error" }} period="Last hour" />
          </Card>
        </Specimen>
        <Specimen name="With a chart" caption="under the period">
          <Card className="w-60">
            <Stat label="CPU" value="18%" comparison={{ text: "Down 6%" }} period={
                <>
                  <span className="font-mono">fra-web-1</span>, last 24 hours
                </>
              }>
              <Sparkline {...cpu} width={198} label="CPU over the last 24 hours, peaking at 64%" />
            </Stat>
          </Card>
        </Specimen>
      </Section>

      <Section title="StatRow" description="Side-column summary rows: 64px, a 148px sparkline on the right.">
        <Specimen name="In a card" caption="400px side column; no comparison here">
          <Card className="w-[400px]">
            <CardHeader title="Last 24 hours">
              <Link variant="card" href="#">
                Analytics
              </Link>
            </CardHeader>
            <StatRow label="Requests" value="28.4" unit="K" chart={<Sparkline {...requests} label="Requests over the last 24 hours, from 790 to 1,420 a minute" />} />
            <StatRow label="p95 response" value="182" unit="ms" chart={<Sparkline {...p95} threshold={{ value: 200, label: "200 ms" }} label="p95 response time, above 200 ms twice" />} />
            <StatRow label="Error rate" value="0.4%" chart={<Sparkline {...errors} label="Error rate over the last 24 hours, 0.2% to 0.6%" />} />
          </Card>
        </Specimen>
      </Section>

      <Section title="DataTable" description="A plain table in a card. Status leads when the list is about state.">
        <Specimen name="Full list · rich rows" caption="64px rows with meters, the ⋯ always visible; fra-web-1 hovered, fra-web-2 selected, nyc-db-1 has no metrics" wide>
          <Card className="w-full">
            <ServerRows hovered="fra-web-1" selected="fra-web-2" />
            <CardFooter note="Showing 1–4 of 4 servers" />
          </Card>
        </Specimen>
        <Specimen name="Summary card · two-line rows" caption="56px rows; overview cards leave out the ⋯; numbers right-aligned" wide>
          <Card className="w-full">
            <CardHeader title="Recent deployments">
              <Link variant="card" href="#">
                All deployments
              </Link>
            </CardHeader>
            <DataTable aria-label="Recent deployments">
              <TableHead>
                <HeaderCell className="w-36">Status</HeaderCell>
                <HeaderCell>Deployment</HeaderCell>
                <HeaderCell className="w-28">Environment</HeaderCell>
                <HeaderCell align="right" className="w-32">
                  Duration
                </HeaderCell>
                <HeaderCell align="right" className="w-32">
                  Started
                </HeaderCell>
              </TableHead>
              <TableBody>
                {deployments.map((d) => (
                  <Row key={d.site}>
                    <Cell>
                      <StatusLabel kind={d.status}>{d.word}</StatusLabel>
                    </Cell>
                    <Cell>
                      <RowTitle
                        title={d.title}
                        meta={[
                          d.site,
                          <span className="font-mono">{d.branch}</span>,
                          <span className="font-mono">{d.commit}</span>,
                          d.author,
                        ]}
                      />
                    </Cell>
                    <Cell>
                      <Badge tone="environment">{d.env}</Badge>
                    </Cell>
                    <Cell align="right" className="text-muted">
                      {d.duration}
                    </Cell>
                    <Cell align="right" className="text-muted">
                      <Tooltip content={d.full}>
                        <time dateTime={d.iso}>{d.started}</time>
                      </Tooltip>
                    </Cell>
                  </Row>
                ))}
              </TableBody>
            </DataTable>
          </Card>
        </Specimen>
        <Specimen name="Empty" caption="the EmptyState in the card, no header row" wide>
          <Card className="w-full">
            <CardHeader title="Servers" />
            <EmptyState
              icon={ServerIcon}
              title="No servers yet"
              actions={
                <Button variant="primary" size="lg" icon={AddIcon}>
                  Add server
                </Button>
              }
            >
              Add a server from Hetzner or DigitalOcean, or any machine you can reach over SSH.
            </EmptyState>
          </Card>
        </Specimen>
      </Section>

      <Section title="Kbd, Code, Avatar">
        <Specimen name="Kbd" caption="a chord is one key">
          <p className="flex items-center gap-1.5 text-ui text-muted">
            Search <Kbd>⌘K</Kbd>
          </p>
          <Kbd>Esc</Kbd>
          <Kbd>R</Kbd>
        </Specimen>
        <Specimen name="Code" caption="mono 12 on --inset">
          <p className="text-ui">
            Run <Code>npm run build</Code> locally to see the same error.
          </p>
        </Specimen>
        <Specimen name="CodeBlock" caption="a command to copy whole; long lines wrap anywhere">
          <CodeBlock
            className="w-[480px] max-w-full"
            value="curl -fsSL https://deploykit.example.com/agent/v1/install.sh | sudo sh -s -- --join dkj_01mabt5jjjev4rjy9xrjq2nbqg.Q7ZA5JQ2W7XMBR4TNVK3HC6YDP"
            copyLabel="Copy install command"
          />
        </Specimen>
        <Specimen name="CodeBlock past maxLines" caption="scrolls inside; the button copies all of it">
          <CodeBlock
            className="w-[480px] max-w-full"
            maxLines={4}
            value={"#cloud-config\nwrite_files:\n  - path: /run/deploykit/install.sh\n    permissions: '0700'\n    encoding: b64\n    content: IyEvYmluL3NoCnNldCAtZXUK...\nruncmd:\n  - [/run/deploykit/install.sh, --join, dkj_01mabt5jjjev4rjy9xrjq2nbqg]"}
            copyLabel="Copy cloud-init"
          />
        </Specimen>
        <Specimen name="Avatar · 24, 32 and 64" caption="initials on --control, with no picture">
          <Avatar name="Marta Reis" />
          <Avatar name="Tomás Silva" size={32} />
          <Avatar name="Inês Duarte" size={64} />
        </Specimen>
        <Specimen name="Avatar with a picture" caption="cropped to the circle, a 1px --fg rim at 10% over its edge">
          <Avatar name="Marta Reis" src={portrait()} />
          <Avatar name="Marta Reis" src={portrait()} size={32} />
          <Avatar name="Marta Reis" src={portrait()} size={64} />
        </Specimen>
        <Specimen name="A pale picture" caption="the rim keeps its edge on a pale page">
          <Avatar name="Marta Reis" src={portrait("#ffffff")} size={32} />
          <Avatar name="Marta Reis" src={portrait("#ffffff")} size={64} />
        </Specimen>
        <Specimen name="A picture that fails to load" caption="falls back to the initials">
          <Avatar name="Tomás Silva" src="data:image/png;base64," size={32} />
          <Avatar name="Tomás Silva" src="data:image/png;base64," size={64} />
        </Specimen>
        <Specimen name="Avatar with a name">
          <span className="flex items-center gap-2 text-ui">
            <Avatar name="Ana Costa" />
            Ana Costa
          </span>
        </Specimen>
      </Section>
    </>
  );
}
