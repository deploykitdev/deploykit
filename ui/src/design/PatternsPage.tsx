import { useState } from "react";
import { AppLogo } from "../components/AppLogo";
import { AttentionList, type AttentionItem } from "../components/AttentionList";
import { BarList } from "../components/BarList";
import { Button } from "../components/Button";
import { CalendarHeatmap, dayKey, type CalendarDay } from "../components/CalendarHeatmap";
import { Card, CardBody, CardFooter, CardHeader } from "../components/Card";
import { ChoiceCard, ChoiceCardGroup } from "../components/ChoiceCard";
import { ColumnChart, type Column } from "../components/ColumnChart";
import { EnvRow, envColumns } from "../components/EnvRow";
import { FormSection } from "../components/FormSection";
import { AddIcon, GuideIcon, RepositoryIcon, ServerIcon, SSHKeyIcon, TerminalIcon } from "../components/icons";
import { KeyValueList } from "../components/KeyValueList";
import { Link } from "../components/Link";
import { LineChart } from "../components/LineChart";
import { LinkRow } from "../components/LinkRow";
import { MeterRow } from "../components/MeterRow";
import { OptionTable, type OptionTableItem } from "../components/OptionTable";
import { OptionList } from "../components/OptionList";
import { PickerList, type PickerItem } from "../components/PickerList";
import { ProblemsStatus } from "../components/ProblemsStatus";
import { Markdown } from "../components/Markdown";
import { NamedServiceMarks } from "../components/NamedServiceMarks";
import { MarkLegend, ServiceMarks } from "../components/ServiceMark";
import { ShareBar } from "../components/ShareBar";
import { formatAgo } from "../format";
import { hours, hourTitles } from "./hours";
import { Section, Specimen } from "./Specimen";

// One fixed moment, so times on the page read the same every day.
const now = new Date(2026, 11, 16, 12, 58);
const ago = (minutes: number) => new Date(now.getTime() - minutes * 60_000);

const noteLogo = (fill: string) => `data:image/svg+xml,${encodeURIComponent(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="${fill}" d="M4 3h16v12l-6 6H4z"/></svg>`)}`;

const mono = (s: string) => <span className="font-mono">{s}</span>;

const attention: AttentionItem[] = [
  {
    id: "disk",
    kind: "warning",
    title: <>{mono("fra-web-1")} disk is 82% full</>,
    description: "At this rate it fills in about 9 days.",
    since: ago(19 * 60 + 38),
    action: { label: "View server", to: "#" },
  },
  {
    id: "build",
    kind: "error",
    title: <>{mono("reports")} #31 failed at build</>,
    description: "npm run build exited with code 1. The previous deployment is still live.",
    since: ago(17),
    action: { label: "Open build log", to: "#" },
  },
  {
    id: "db",
    kind: "unreachable",
    title: <>{mono("nyc-db-1")} is unreachable</>,
    description: "No heartbeat for 3h 46m. Sites using its database are down.",
    since: ago(226),
    action: { label: "View server", to: "#" },
  },
];

const requests = [312, 248, 190, 164, 151, 178, 296, 612, 1104, 1486, 1622, 1710, 1580, 1694, 1932, 1804, 1650, 1512, 1388, 1206, 980, 774, 560, 402];
const columns: Column[] = hours.map((label, i) => ({ label, title: hourTitles[i], value: requests[i] }));
const p95 = [212, 204, 198, 196, 190, 202, 236, 288, 342, 376, 398, 412, 404, 468, 552, 518, 446, 410, 392, 360, 318, 284, 248, 226];
const p50 = [88, 84, 82, 80, 79, 83, 94, 112, 131, 142, 150, 156, 152, 171, 198, 186, 166, 154, 147, 138, 122, 108, 96, 90];

// A year of deployments, a fixed pattern rather than random, so the page
// reads the same every day: busier through the year, quiet at weekends and
// for two weeks in August.
const yearDays = 52 * 7 + 3;
const year: CalendarDay[] = Array.from({ length: yearDays }, (_, i) => {
  const date = new Date(2026, 11, 16 - (yearDays - 1 - i));
  const weekend = date.getDay() === 0 || date.getDay() === 6;
  const august = date.getMonth() === 7 && date.getDate() >= 3 && date.getDate() <= 16;
  const wobble = [0, 2, 1, 3, 0, 1, 4, 2, 0, 3, 1, 2, 0][(i * 7 + Math.floor(i / 5)) % 13];
  const value = august ? 0 : weekend ? (i % 9 === 0 ? 1 : 0) : Math.max(0, Math.round((i / yearDays) * 4 + wobble - 1));
  return { date: dayKey(date), value };
});
const yearFrom = year[0].date;
const yearTo = year[year.length - 1].date;
// A team made ten weeks ago, deploying for the last three.
const teamSince = dayKey(new Date(2026, 11, 16 - 70));
const firstWeeks = year.filter((d) => d.date >= dayKey(new Date(2026, 11, 16 - 18)));
const deployWords = (n: number) => `${n === 0 ? "No" : n.toLocaleString("en-GB")} ${n === 1 ? "deployment" : "deployments"}`;

const formatRequests = (v: number) => `${v.toLocaleString("en-GB")} requests`;
const formatMs = (v: number) => `${v.toLocaleString("en-GB")} ms`;
const deploy = [{ at: 13.4, label: "#32 deployed" }];
const chartWidth = 934;

const repositories: PickerItem[] = [
  { value: "docs", title: "northwind/docs", date: ago(5 * 1440 + 200), meta: [<span key="b">main</span>, <span key="p">pushed {formatAgo(ago(5 * 1440 + 200), now)}</span>] },
  { value: "storefront", title: "northwind/storefront", date: ago(1), meta: [<span key="b">main</span>, <span key="p">pushed {formatAgo(ago(1), now)}</span>, <span key="s">Has a site</span>] },
  { value: "api", title: "northwind/api", date: ago(190), meta: [<span key="b">main</span>, <span key="p">pushed {formatAgo(ago(190), now)}</span>] },
  { value: "reports", title: "northwind/reports", date: ago(1500), meta: [<span key="b">release</span>, <span key="p">pushed {formatAgo(ago(1500), now)}</span>, <span key="s">Has a site</span>] },
  { value: "marketing", title: "northwind/marketing-site", date: ago(23 * 1440), meta: [<span key="b">main</span>, <span key="p">pushed {formatAgo(ago(23 * 1440), now)}</span>] },
];

const serverOptions = [
  { value: "fra-web-1", label: "fra-web-1", mono: true, detail: "Falkenstein, 2 vCPU, 4 GB" },
  { value: "fra-web-2", label: "fra-web-2", mono: true, detail: "Falkenstein, 2 vCPU, 4 GB" },
  { value: "ams-web-1", label: "ams-web-1", mono: true, detail: "Amsterdam, 4 vCPU, 8 GB" },
  { value: "nyc-db-1", label: "nyc-db-1", mono: true, disabled: true, reason: "Unreachable since 09:12" },
];

const sizeRow = (id: string, cpus: number, memory: number, disk: number, price: string, note?: string, disabled = false): OptionTableItem => ({
  value: id,
  label: id,
  mono: true,
  disabled,
  facts: [note],
  cells: [cpus, `${memory} GB`, `${disk} GB`, <span className="font-medium text-fg group-data-disabled:font-normal group-data-disabled:text-subtle">{price}</span>],
});

const sizeItems: OptionTableItem[] = [
  { band: "amd64", title: "x86", text: "Intel and AMD. Runs any app's image." },
  sizeRow("cpx22", 2, 4, 80, "€9.13", "Recommended to start"),
  sizeRow("cx33", 4, 8, 80, "€11.06"),
  { band: "arm64", title: "Arm", text: "Some apps' images only run on x86." },
  sizeRow("cax21", 4, 8, 80, "€8.33"),
  { band: "sold-out", title: "Out of stock", text: "Hetzner has none in Falkenstein right now." },
  sizeRow("cx23", 2, 4, 40, "€7.37", "x86", true),
  { band: "not-made", title: "Not made here", text: <span className="font-mono">cx53</span> },
];

function EnvironmentRows() {
  const [rows, setRows] = useState([
    { id: 1, name: "NODE_ENV", value: "production", secret: false, saved: true },
    { id: 2, name: "DATABASE_URL", value: "", secret: true, saved: true },
    { id: 3, name: "SESSION_SECRET", value: "k3v9-Qp2x-7LmW-a81Z-r0Te", secret: true, saved: false, revealed: true },
    { id: 4, name: "STRIPE_KEY", value: "sk_live_51Hx9", secret: true, saved: false },
  ]);
  return (
    <div className="flex flex-col gap-2">
      <div className={`${envColumns} text-xs text-muted`} aria-hidden>
        <span>Name</span>
        <span>Value</span>
      </div>
      {rows.map((r) => (
        <EnvRow
          key={r.id}
          name={r.name}
          value={r.value}
          secret={r.secret}
          saved={r.saved}
          defaultRevealed={r.revealed}
          onNameChange={(name) => setRows(rows.map((x) => (x.id === r.id ? { ...x, name } : x)))}
          onValueChange={(value) => setRows(rows.map((x) => (x.id === r.id ? { ...x, value } : x)))}
          onRemove={() => setRows(rows.filter((x) => x.id !== r.id))}
        />
      ))}
      <div>
        <Button size="sm" icon={AddIcon} onClick={() => setRows([...rows, { id: Date.now(), name: "", value: "", secret: true, saved: false }])}>
          Add variable
        </Button>
      </div>
    </div>
  );
}

export default function PatternsPage() {
  return (
    <>
      <Section title="Card" description="One subject per card: a 48px header, then rows flush to the edges or a body padded 20, then an optional footer.">
        <Specimen name="With rows" caption="rows keep their own 20px sides, --line between">
          <Card className="w-[300px]">
            <CardHeader title="Domains">
              <Link variant="card" to="#">
                View all
              </Link>
            </CardHeader>
            <div className="flex h-11 items-center border-b border-line px-5 font-mono text-ui">shop.northwind.eu</div>
            <div className="flex h-11 items-center px-5 font-mono text-ui">www.northwind.eu</div>
          </Card>
        </Specimen>
        <Specimen name="With a body" caption="one short fact on the right of the header">
          <Card className="w-[300px]">
            <CardHeader title="Backups">Daily at 03:00</CardHeader>
            <CardBody>
              <p className="text-ui text-muted">The last backup finished at 03:04 and took 2m 4s. Backups are kept for 14 days.</p>
            </CardBody>
          </Card>
        </Specimen>
        <Specimen name="With a footer" caption="a note on the left, actions on the right, primary last">
          <Card className="w-[320px]">
            <CardHeader title="Server size" />
            <CardBody>
              <p className="text-ui">
                {mono("fra-web-1")} moves to 4 vCPU and 8 GB. It reboots once, for about a minute.
              </p>
            </CardBody>
            <CardFooter note="About €15 a month">
              <Button variant="primary">Resize server</Button>
            </CardFooter>
          </Card>
        </Specimen>
      </Section>

      <Section title="AttentionList" description="Open problems that need a person, worst first: unreachable, failed, warning, then newest first. Given here in the opposite order.">
        <Specimen name="Needs attention" caption="64px rows; the action names where it goes" wide>
          <Card className="w-full">
            <CardHeader title="Needs attention">3 open</CardHeader>
            <AttentionList items={attention} now={now} />
          </Card>
        </Specimen>
        <Specimen name="Nothing open" caption="a fixed problem leaves the list" wide>
          <Card className="w-full">
            <CardHeader title="Needs attention" />
            <AttentionList items={[]} now={now} />
          </Card>
        </Specimen>
      </Section>

      <Section title="ProblemsStatus" description="An app's or server's open problems behind its status in the page header. The page carries no problem card.">
        <Specimen name="Three open" caption="the same AttentionList, in a 560px popover" wide>
          <div className="h-80 w-full">
            <ProblemsStatus kind="warning" label="Degraded" items={attention} now={now} defaultOpen />
          </div>
        </Specimen>
        <Specimen name="One open" caption="closed, as the page shows it">
          <ProblemsStatus kind="warning" label="Degraded" items={attention.slice(1, 2)} now={now} />
        </Specimen>
        <Specimen name="Nothing open" caption="the plain StatusLabel">
          <ProblemsStatus kind="healthy" label="Running" items={[]} now={now} />
        </Specimen>
      </Section>

      <Section title="MeterRow" description="A server in 80px. When a meter is high, the status says what it means.">
        <Specimen name="Servers" caption="hover shown forced on the second row; meters in fixed 80px columns" wide>
          <Card className="w-full">
            <CardHeader title="Servers">
              <Link variant="card" to="#">
                View all
              </Link>
            </CardHeader>
            <MeterRow name="fra-web-1" to="#" status={{ kind: "healthy", label: "Healthy" }} place={["Hetzner", "Falkenstein", "49.12.104.7"]} metrics={{ cpu: 34, memory: 61, disk: 48 }} />
            <MeterRow
              name="fra-web-2"
              to="#"
              className="bg-row-hover"
              status={{ kind: "warning", label: "Disk almost full" }}
              place={["Hetzner", "Falkenstein", "49.12.104.9"]}
              metrics={{ cpu: 22, memory: 57, disk: 82 }}
            />
            <MeterRow name="nyc-db-1" to="#" status={{ kind: "unreachable", label: "Unreachable" }} place={["DigitalOcean", "New York", "167.99.6.21"]} metrics={null} />
            <MeterRow name="ams-web-1" to="#" status={{ kind: "running", label: "Provisioning" }} place={["Hetzner", "Amsterdam"]} metrics={null} />
          </Card>
        </Specimen>
      </Section>

      <Section title="KeyValueList" description="Details of one thing: 32px rows, 104px labels in --muted.">
        <Specimen name="Details" caption="mono for machine values">
          <Card className="w-[400px]">
            <CardHeader title="Details" />
            <CardBody className="py-2">
              <KeyValueList
                items={[
                  { label: "Provider", value: "Hetzner Cloud" },
                  { label: "Region", value: "Falkenstein, Germany" },
                  { label: "Address", value: "49.12.104.7", mono: true },
                  { label: "Size", value: "2 vCPU, 4 GB memory, 80 GB disk" },
                  { label: "System", value: "Ubuntu 24.04" },
                  { label: "Created", value: "4 Nov" },
                ]}
              />
            </CardBody>
          </Card>
        </Specimen>
      </Section>

      <Section title="ColumnChart" description="Columns in --data-quiet; one value at most in --fg. Dashed rules for deployments. Focus it and use the arrow keys.">
        <Specimen name="Requests per hour" caption="the peak emphasised and labelled, a deployment marked" wide>
          <Card className="w-full">
            <CardHeader title="Requests">Last 24 hours</CardHeader>
            <CardBody>
              <ColumnChart data={columns} label="Requests per hour" format={formatRequests} emphasis="max" markers={deploy} tickEvery={3} width={chartWidth} height={200} />
            </CardBody>
          </Card>
        </Specimen>
        <Specimen name="Hovered" caption="the column turns --data-2; the tooltip sits at e2, 8px above it" wide>
          <Card className="w-full">
            <CardBody>
              <ColumnChart data={columns} label="Requests per hour" format={formatRequests} emphasis="max" markers={deploy} tickEvery={3} width={chartWidth} height={200} active={19} />
            </CardBody>
          </Card>
        </Specimen>
        <Specimen name="No traffic yet" caption="gridlines and labels hold the space" wide>
          <Card className="w-full">
            <CardBody>
              <ColumnChart data={columns.map((c) => ({ ...c, value: 0 }))} label="Requests per hour" format={formatRequests} tickEvery={3} width={chartWidth} height={120} empty="No requests in the last 24 hours" />
            </CardBody>
          </Card>
        </Specimen>
      </Section>

      <Section title="LineChart" description="Lines in --data and --data-2, named at their ends; above the threshold they turn --warning. Stacked under the columns, the hours line up.">
        <Specimen name="Response time" caption="p95 crosses the 500 ms threshold after the deployment" wide>
          <Card className="w-full">
            <CardHeader title="Response time">Last 24 hours</CardHeader>
            <CardBody>
              <LineChart
                labels={hours}
                titles={hourTitles}
                series={[
                  { name: "p95", values: p95 },
                  { name: "p50", values: p50 },
                ]}
                label="Response time, p95 and p50"
                format={formatMs}
                threshold={{ value: 500, label: "500 ms" }}
                markers={deploy}
                tickEvery={3}
                width={chartWidth}
                height={200}
              />
            </CardBody>
          </Card>
        </Specimen>
        <Specimen name="Hovered" caption="a dashed rule at the pointer, a dot on each line, every series top line first" wide>
          <Card className="w-full">
            <CardBody>
              <LineChart
                labels={hours}
                titles={hourTitles}
                series={[
                  { name: "p95", values: p95 },
                  { name: "p50", values: p50 },
                ]}
                label="Response time, p95 and p50"
                format={formatMs}
                threshold={{ value: 500, label: "500 ms" }}
                markers={deploy}
                tickEvery={3}
                width={chartWidth}
                height={200}
                active={8}
              />
            </CardBody>
          </Card>
        </Specimen>
      </Section>

      <Section title="CalendarHeatmap" description="A daily count over months: a square a day, a column a week, Monday on top. --line for none, then three even shades. It shows as many of the latest weeks as fit. Focus it and use the arrow keys.">
        <Specimen name="Deployments" caption="mono, the default: the neutral --data ramp" wide>
          <Card>
            <CardHeader title="Deployments">Last 12 months</CardHeader>
            <CardBody>
              <CalendarHeatmap data={year} label="Deployments over the last 12 months" format={deployWords} />
            </CardBody>
          </Card>
        </Specimen>
        <Specimen name="Colour" caption="tone=color, green, for an activity calendar" wide>
          <Card>
            <CardHeader title="Deployments">Last 12 months</CardHeader>
            <CardBody>
              <CalendarHeatmap data={year} label="Deployments over the last 12 months" format={deployWords} tone="color" />
            </CardBody>
          </Card>
        </Specimen>
        <Specimen name="Hovered" caption="a 1px ring on a 1px --surface gap; the tooltip at e2, 8px above the ring" wide>
          <Card>
            <CardBody>
              <CalendarHeatmap data={year} label="Deployments over the last 12 months" format={deployWords} tone="color" active={year[year.length - 38].date} />
            </CardBody>
          </Card>
        </Specimen>
        <Specimen name="Narrow" caption="in 420px it keeps the latest weeks">
          <Card className="w-[420px]">
            <CardBody>
              <CalendarHeatmap data={year} label="Deployments over the last 12 months" format={deployWords} tone="color" />
            </CardBody>
          </Card>
        </Specimen>
        <Specimen name="A new team" caption="the full year; days before the team are outlines" wide>
          <Card>
            <CardBody>
              <CalendarHeatmap data={firstWeeks} from={yearFrom} to={yearTo} since={teamSince} label="Deployments since the team started" format={deployWords} tone="color" />
            </CardBody>
          </Card>
        </Specimen>
        <Specimen name="Nothing yet" caption="the empty days hold the space; the line takes the legend's place" wide>
          <Card>
            <CardBody>
              <CalendarHeatmap data={[]} from={yearFrom} to={yearTo} since={teamSince} label="Deployments since the team started" empty="No deployments yet" tone="color" />
            </CardBody>
          </Card>
        </Specimen>
      </Section>

      <Section title="BarList" description="A ranked top five, largest first. The bar is --data, never a status colour.">
        <Specimen name="Slowest routes" caption="48px rows; method in a 40px column">
          <Card className="w-[460px]">
            <CardHeader title="Slowest routes">p95, last 24 hours</CardHeader>
            <BarList
              label="Slowest routes"
              format={formatMs}
              className="py-1"
              items={[
                { method: "GET", label: "/account/orders", value: 388 },
                { method: "POST", label: "/checkout/pay", value: 812 },
                { method: "GET", label: "/search", value: 534 },
                { method: "POST", label: "/api/cart/items", value: 296 },
                { method: "GET", label: "/products/:slug", value: 241 },
                { method: "GET", label: "/", value: 118 },
              ]}
            />
          </Card>
        </Specimen>
      </Section>

      <Section title="ShareBar" description="One total split into parts. Status colours only for the parts that are problems; the key carries the numbers.">
        <Specimen name="Status codes" caption="5xx at 0.2% still shows, at least 4px">
          <Card className="w-[460px]">
            <CardHeader title="Status codes">412,806 responses</CardHeader>
            <CardBody>
              <ShareBar
                label="Responses by status code"
                parts={[
                  { label: "2xx", value: 377304, tone: "data" },
                  { label: "3xx", value: 24356, tone: "data-2" },
                  { label: "4xx", value: 10320, tone: "warning" },
                  { label: "5xx", value: 826, tone: "error" },
                ]}
              />
            </CardBody>
          </Card>
        </Specimen>
      </Section>

      <Section title="ChoiceCard" description="A radio group where each option needs a sentence and a fact. Selected: a 2px ink border and a filled radio.">
        <Specimen name="Where it runs" caption="the second card selected" wide>
          <ChoiceCardGroup label="Where should sites run?" defaultValue="new" className="w-full">
            <ChoiceCard value="local" title="This machine" description="Sites run beside deploykit, on the server it is installed on." fact="Free" />
            <ChoiceCard value="new" title="A new server" description="deploykit creates one on Hetzner Cloud and sets it up for you." fact="From €4.51 a month" />
            <ChoiceCard value="own" title="A server you have" description="Connect any Ubuntu server you can reach over SSH." fact="Ubuntu 22.04 or 24.04" />
          </ChoiceCardGroup>
        </Specimen>
        <Specimen name="ServiceMarks and MarkLegend" caption="one 8px mark a service: public first, databases last">
          <ServiceMarks services={["database", "public", "internal", "internal"]} />
          <MarkLegend />
        </Specimen>
        <Specimen name="NamedServiceMarks" caption="hover, tap or focus a square for its service">
          <NamedServiceMarks
            label="What Immich runs"
            services={[
              { name: "immich", machineNamed: true, standing: "public", role: "Opens in the browser", about: "The website, the server your phone uploads to, and the work on each photo and video", image: "ghcr.io/immich-app/immich-server:v4.0.1" },
              { name: "valkey", machineNamed: true, standing: "internal", role: "Redis", about: "Photos and videos waiting to be processed", image: "valkey/valkey:9.0" },
              { name: "PostgreSQL 17", machineNamed: false, standing: "database", role: "Set up by deploykit" },
            ]}
          />
        </Specimen>
        <Specimen name="AppLogo from a catalog entry" caption="its own image, with another on dark">
          <AppLogo name="Notes" src={noteLogo("#18181b")} srcDark={noteLogo("#fafafa")} />
          <AppLogo name="Notes" src={noteLogo("#18181b")} srcDark={noteLogo("#fafafa")} size="lg" />
        </Specimen>
        <Specimen name="Markdown" caption="a text someone else wrote; HTML shows as typed">
          <Markdown>{"Keeps your notes. See [its site](https://example.com).\n\n## Good to know\n\n- **Set up email** first.\n- The editor is at `/admin`.\n- <b>HTML</b> stays text."}</Markdown>
        </Specimen>
        <Specimen name="With a logo" caption="for 2 to 4 choices people know by their logo; the 32px AppLogo after the radio" wide>
          <ChoiceCardGroup label="Account" defaultValue="production" className="w-full">
            <ChoiceCard value="production" media={<AppLogo name="Hetzner" />} title="Production" description="Hetzner, 3 servers" />
            <ChoiceCard value="experiments" media={<AppLogo name="Hetzner" />} title="Experiments" description="Hetzner, no servers yet" />
          </ChoiceCardGroup>
        </Specimen>
        <Specimen name="Hover, focus and disabled" caption="disabled, the sentence says why" wide>
          <ChoiceCardGroup label="Where should sites run?" className="w-full">
            <ChoiceCard value="local" title="This machine" description="Sites run beside deploykit, on the server it is installed on." fact="Free" forceHover />
            <ChoiceCard value="new" title="A new server" description="deploykit creates one on Hetzner Cloud and sets it up for you." fact="From €4.51 a month" forceFocus />
            <ChoiceCard value="own" title="A server you have" description="Add an SSH key to your team first, so deploykit can connect." fact="Ubuntu 22.04 or 24.04" disabled />
          </ChoiceCardGroup>
        </Specimen>
      </Section>

      <Section title="OptionTable" description="One of many options whose numbers are the point: one radiogroup with columns, banded by group, what can't be chosen last.">
        <Specimen name="Sizes" caption="the chosen row takes the full-width --hover fill; sold-out rows stay, disabled; sizes never made are named once" wide>
          <Card className="w-full">
            <CardHeader title="Sizes in Falkenstein">Hetzner's prices</CardHeader>
            <OptionTable
              label="Size"
              columns={[
                { header: "CPUs", align: "right", width: "48px" },
                { header: "Memory", align: "right", width: "72px" },
                { header: "Disk", align: "right", width: "72px", hideOnNarrow: true },
                { header: "A month", align: "right", width: "80px" },
              ]}
              items={sizeItems}
              defaultValue="cpx22"
            />
          </Card>
        </Specimen>
      </Section>

      <Section title="FormSection" description="Long settings forms in sections: title and one line of help on the left, controls on the right. With OptionList and EnvRow.">
        <Specimen name="Site settings" caption="unavailable options stay, disabled, with the reason; secrets are always dots" wide>
          <Card className="w-full">
            <FormSection title="Servers" description="Where storefront runs. Requests are spread across every server checked.">
              <OptionList label="Run on" name="servers" options={serverOptions} defaultValue={["fra-web-1", "fra-web-2"]} />
            </FormSection>
            <FormSection title="Environment" description="Variables every build and process of storefront can read.">
              <EnvironmentRows />
            </FormSection>
            <CardFooter note="Saving starts a new deployment.">
              <Button variant="ghost">Cancel</Button>
              <Button variant="primary">Save changes</Button>
            </CardFooter>
          </Card>
        </Specimen>
      </Section>

      <Section title="PickerList" description="Choose one thing from a searchable list, newest push first. Selected: the inset rounded --hover fill and a tick.">
        <Specimen name="Repository" caption="storefront selected, reports highlighted from the keyboard (forced); arrows move, Enter picks">
          <Card className="w-[460px]">
            <CardHeader title="Repository" />
            <CardBody>
              <PickerList label="Repository" noun="repositories" placeholder="Search repositories" items={repositories.map((r) => ({ ...r, icon: RepositoryIcon }))} defaultValue="storefront" forceActive={2} />
            </CardBody>
          </Card>
        </Specimen>
        <Specimen name="No match" caption="the empty search offers a way back">
          <Card className="w-[460px]">
            <CardHeader title="Repository" />
            <CardBody>
              <PickerList label="Repository" noun="repositories" placeholder="Search repositories" items={repositories} defaultQuery="billing" />
            </CardBody>
          </Card>
        </Specimen>
      </Section>

      <Section title="LinkRow" description="A card of places to go. The whole row is the link.">
        <Specimen name="Guides" caption="the second row hovered, the third focused (forced)">
          <Card className="w-[400px]">
            <CardHeader title="Guides" />
            <LinkRow icon={ServerIcon} to="#">
              Add your first server
            </LinkRow>
            <LinkRow icon={TerminalIcon} to="#" className="bg-row-hover">
              Deploy from the command line
            </LinkRow>
            <LinkRow icon={SSHKeyIcon} to="#" className="rounded-md outline-2 -outline-offset-2 outline-focus">
              Connect with an SSH key
            </LinkRow>
            <LinkRow icon={GuideIcon} href="https://deploykit.dev/docs">
              Read the documentation
            </LinkRow>
          </Card>
        </Specimen>
        <Specimen name="Status" caption="a row that reports a state looks as its StatusLabel would">
          <Card className="w-[400px]">
            <CardHeader title="Upkeep" />
            <LinkRow status="running" to="#">
              Installing updates
            </LinkRow>
            <LinkRow status="warning" to="#">
              Needs a reboot to finish updating
            </LinkRow>
            <LinkRow status="healthy" to="#">
              Every package is up to date
            </LinkRow>
          </Card>
        </Specimen>
      </Section>
    </>
  );
}
