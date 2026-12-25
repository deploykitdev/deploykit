import type { ReactNode } from "react";
import { Alert } from "../components/Alert";
import { Button, buttonClass } from "../components/Button";
import { Card, CardHeader } from "../components/Card";
import { Code } from "../components/Code";
import { ChangeNotice } from "../components/ChangeNotice";
import { ConnectionStrip, useRetry } from "../components/ConnectionStrip";
import { Cell, DataTable, HeaderCell, Row, TableBody, TableHead } from "../components/DataTable";
import { EmptyState } from "../components/EmptyState";
import { AddIcon, DeployIcon, GuideIcon, SearchIcon } from "../components/icons";
import { Link, LinkButton } from "../components/Link";
import { Progress, SegmentedProgress } from "../components/Progress";
import { Skeleton, SkeletonGroup, SkeletonText } from "../components/Skeleton";
import { Sparkline } from "../components/Sparkline";
import { StatRow } from "../components/Stat";
import { hourTitles } from "./hours";
import { Section, Specimen } from "./Specimen";

const steps = ["Clone", "Build", "Activate", "Health check"];
const requests = { titles: hourTitles, format: (v: number) => `${v.toLocaleString("en-GB")} a minute`, data: [820, 860, 790, 910, 1040, 1180, 1320, 1290, 1210, 1260, 1380, 1420, 1350, 1240, 1190, 1230, 1300, 1270, 1180, 1100, 990, 940, 900, 880] };
const p95 = { titles: hourTitles, format: (v: number) => `${v} ms`, data: [142, 150, 138, 161, 170, 168, 176, 190, 194, 186, 178, 175, 188, 182, 179, 186, 192, 188, 187, 179, 181, 189, 184, 182] };

function StaleTraffic({ children }: { children: ReactNode }) {
  return (
    <Card className="w-[400px]">
      <CardHeader title="Last 24 hours">
        <Link variant="card" href="#">
          Analytics
        </Link>
      </CardHeader>
      {children}
      <StatRow label="Requests" value="28.4" unit="K" chart={<Sparkline {...requests} label="Requests over the last 24 hours, as of 12:56:49" />} />
      <StatRow label="p95 response" value="182" unit="ms" chart={<Sparkline {...p95} label="p95 response time over the last 24 hours, as of 12:56:49" />} />
    </Card>
  );
}

function LiveStrip() {
  const { retryIn, retryNow } = useRetry(true, () => {});
  return <ConnectionStrip asOf="12:56:49" retryIn={retryIn} onRetry={retryNow} />;
}

export default function FeedbackPage() {
  return (
    <>
      <Section title="Alert" description="Inline, at the top of the region it concerns. The status colours the icon and title; the body stays --fg.">
        <Specimen name="Error" caption="what happened, what it means for visitors, then what to do" wide>
          <Alert
            status="error"
            title={
              <>
                Build failed at <span className="font-mono">npm run build</span>
              </>
            }
            className="w-[640px]"
            action={
              <a href="#" className={buttonClass({ size: "sm" })}>
                Open build log
              </a>
            }
          >
            The previous deployment is still live. Nothing changed for visitors.
          </Alert>
        </Specimen>
        <Specimen name="Warning" wide>
          <Alert
            status="warning"
            title={
              <>
                <span className="font-mono">nyc-db-1</span> is unreachable
              </>
            }
            className="w-[640px]"
            action={
              <a href="#" className={buttonClass({ size: "sm" })}>
                View server
              </a>
            }
          >
            It stopped answering at 12:41. <span className="font-mono">billing</span> returns errors to visitors until it is back.
          </Alert>
        </Specimen>
        <Specimen name="Success" wide>
          <Alert
            status="success"
            title={
              <>
                <span className="font-mono">fra-web-1</span> is ready
              </>
            }
            className="w-[640px]"
          >
            Docker, Caddy and Postgres are installed. Add a site to deploy to it.
          </Alert>
        </Specimen>
        <Specimen name="Info" caption="neutral: blue belongs to the brand" wide>
          <Alert status="info" title="Registration is closed" className="w-[640px]">
            Only people you invite can join. Start deploykit with <Code>--allow-signup</Code> to let anyone register.
          </Alert>
        </Specimen>
        <Specimen name="Title only" wide>
          <Alert status="warning" title="The TLS certificate for shop.example.com expires in 12 days" className="w-[640px]" />
        </Specimen>
      </Section>

      <Section title="EmptyState" description="An icon tile, a title, one sentence, then the actions.">
        <Specimen name="First run" caption="teaches, and offers one primary, after the secondary" wide>
          <Card className="w-full">
            <EmptyState
              icon={DeployIcon}
              title="Deploy your first site"
              actions={
                <>
                  <Button size="lg" icon={GuideIcon}>
                    Read the guide
                  </Button>
                  <Button variant="primary" size="lg" icon={AddIcon}>
                    Add site
                  </Button>
                </>
              }
            >
              Connect a repository and deploykit builds it on <span className="font-mono">fra-web-1</span> on every push to main.
            </EmptyState>
          </Card>
        </Specimen>
        <Specimen name="Empty search" caption="offers a way back" wide>
          <Card className="w-full">
            <EmptyState icon={SearchIcon} title="No deployments match “gift card”" actions={<Button>Clear search</Button>}>
              Try another word, or clear the search to see all 218 deployments.
            </EmptyState>
          </Card>
        </Specimen>
      </Section>

      <Section title="Skeleton" description="Holds the layout still while data loads. Appears after 300ms, never sooner. Static.">
        <Specimen name="Table rows" caption="56px rows, the header row stays real" wide>
          <Card className="w-full">
            <CardHeader title="Recent deployments" />
            <SkeletonGroup label="Loading deployments">
              <DataTable aria-hidden>
                <TableHead>
                  <HeaderCell className="w-36">Status</HeaderCell>
                  <HeaderCell>Deployment</HeaderCell>
                  <HeaderCell className="w-28">Environment</HeaderCell>
                  <HeaderCell align="right" className="w-32">
                    Duration
                  </HeaderCell>
                </TableHead>
                <TableBody>
                  {[64, 48, 56].map((w) => (
                    <Row key={w}>
                      <Cell>
                        <SkeletonText width={72} />
                      </Cell>
                      <Cell>
                        <SkeletonText size="sm" width={`${w}%`} />
                        <SkeletonText size="xs" width={`${w - 16}%`} className="mt-0.5" />
                      </Cell>
                      <Cell>
                        <Skeleton className="h-5 w-[84px]" />
                      </Cell>
                      <Cell align="right">
                        <SkeletonText width={48} className="justify-end" />
                      </Cell>
                    </Row>
                  ))}
                </TableBody>
              </DataTable>
            </SkeletonGroup>
          </Card>
        </Specimen>
        <Specimen name="Stat rows" caption="label, metric and chart keep their boxes">
          <Card className="w-[400px]">
            <CardHeader title="Last 24 hours" />
            <SkeletonGroup label="Loading traffic">
              {[0, 1].map((i) => (
                <div key={i} className="flex h-16 items-center gap-3 border-b border-line px-5 last:border-b-0">
                  <div className="flex-1">
                    <SkeletonText width={88} />
                    <SkeletonText size="metric" width={64} />
                  </div>
                  <Skeleton className="h-8 w-[148px]" />
                </div>
              ))}
            </SkeletonGroup>
          </Card>
        </Specimen>
      </Section>

      <Section title="ChangeNotice" description="The app changed a choice in this card without the person choosing it: what and why in --fg, and the way back.">
        <Specimen name="A size the location can't make" caption="under the card header; it leaves on the next choice in this card or the one above" wide>
          <Card className="w-[640px]">
            <CardHeader title="Sizes in Ashburn, VA">Hetzner's prices</CardHeader>
            <ChangeNotice action={<LinkButton>Back to Falkenstein</LinkButton>}>
              <span className="font-mono">cx23</span> isn't made in Ashburn, VA, so <span className="font-mono">cpx22</span> is chosen instead.
            </ChangeNotice>
            <div className="h-20" />
          </Card>
        </Specimen>
      </Section>

      <Section title="ConnectionStrip" description="Live updates stopped: the numbers stay with their “as of” time, and it keeps trying.">
        <Specimen name="Under a minute" caption="36px strip under the card header; retries at 1, 2, 5 and 10 seconds, then every 30">
          <StaleTraffic>
            <ConnectionStrip asOf="12:56:49" retryIn={5} onRetry={() => {}} />
          </StaleTraffic>
        </Specimen>
        <Specimen name="Live, counting down" caption="useRetry drives the countdown and Retry now">
          <StaleTraffic>
            <LiveStrip />
          </StaleTraffic>
        </Specimen>
        <Specimen name="After 60 seconds" caption="a warning Alert at the top of the page; the numbers stay" wide>
          <Alert
            status="warning"
            title="Live updates stopped"
            className="w-[640px]"
            action={
              <Button size="sm" onClick={() => {}}>
                Retry now
              </Button>
            }
          >
            Numbers on this page are as of 12:56:49. deploykit keeps trying every 30 seconds.
          </Alert>
        </Specimen>
      </Section>

      <Section title="Progress" description="Always say what is happening, with a timer for anything over 10 seconds.">
        <Specimen name="Bar" caption="known and many steps">
          <Progress className="w-80" value={44} label="Uploading build output" detail="62 of 140 files" />
        </Specimen>
        <Specimen name="Bar with a timer">
          <Progress className="w-80" value={71} label="Restoring nightly backup" detail="1m 42s so far" />
        </Specimen>
        <Specimen name="Segmented · running" caption="known and few: done --data, current part-filled, pending --control">
          <SegmentedProgress className="w-80" steps={steps} current={1} currentValue={60} label="Building" detail="1m 12s of about 2m" />
        </Specimen>
        <Specimen name="Segmented · done">
          <SegmentedProgress className="w-80" steps={steps} current={4} label="Live" detail="2m 4s" />
        </Specimen>
        <Specimen name="Segmented · failed" caption="the failed step fills --error to where it stopped">
          <SegmentedProgress className="w-80" steps={steps} current={1} currentValue={70} failed label={
              <>
                Build failed at <span className="font-mono">npm run build</span>
              </>
            } detail="48s" />
        </Specimen>
        <Specimen name="Bare segmented bar" caption="in a LiveSummary, beside its own text">
          <SegmentedProgress className="w-40" steps={steps} current={2} currentValue={30} />
        </Specimen>
        <Specimen name="Unknown length" caption="a spinner with the current step">
          <Progress className="w-80" label="Installing Docker" detail="24s so far" />
        </Specimen>
        <Specimen name="Unknown, short" caption="no timer under 10 seconds">
          <Progress className="w-80" label={
              <>
                Checking SSH access to <span className="font-mono">203.0.113.42</span>
              </>
            } />
        </Specimen>
      </Section>
    </>
  );
}
