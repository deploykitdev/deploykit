import type { ReactNode } from "react";
import { Link as RouterLink } from "react-router";
import { formatDuration } from "../format";
import { Card } from "./Card";
import { cx } from "./cx";
import { RunningIcon } from "./icons";
import type { RunStep } from "./Pipeline";
import { SegmentedProgress } from "./Progress";
import { Time } from "./Time";

export type LiveRun = {
  to: string;
  number: number;
  title: string;
  steps: RunStep[];
  /** Seconds since it started. */
  seconds: number;
  /** Seconds it should still take, from the usual times of the steps left. */
  left?: number;
};

function Label({ children }: { children: ReactNode }) {
  return <div className="flex h-4 items-center gap-1 text-xs text-muted">{children}</div>;
}

export function LiveSummary({
  since,
  commit,
  meta,
  health,
  run,
  lastDeployed,
  now,
  className,
}: {
  since: Date;
  commit: ReactNode;
  meta?: ReactNode[];
  /** Two health facts, each a label and its value. */
  health: { label: ReactNode; value: ReactNode }[];
  run?: LiveRun;
  lastDeployed?: Date;
  now?: Date;
  className?: string;
}) {
  return (
    <Card className={cx("@container", className)}>
      <div className="flex flex-col divide-y divide-line @2xl:flex-row @2xl:divide-x @2xl:divide-y-0">
        <div className="min-w-0 flex-1 p-5">
          <Label>
            Live since <Time date={since} now={now} />
          </Label>
          <p className="mt-1 truncate text-base font-semibold">{commit}</p>
          {meta && meta.length > 0 && (
            <p className="mt-0.5 flex min-w-0 items-center gap-3 text-xs text-muted">
              {meta.map((fact, i) => (
                <span key={i} className="shrink-0 last:shrink last:truncate">
                  {fact}
                </span>
              ))}
            </p>
          )}
        </div>
        {/* Side by side when the whole card stacks or is wide; stacked in one column between. */}
        <div className="flex divide-x divide-line @2xl:w-48 @2xl:flex-col @2xl:divide-x-0 @2xl:divide-y @4xl:w-auto @4xl:flex-row @4xl:divide-x @4xl:divide-y-0">
          {health.map((fact, i) => (
            <div key={i} className="min-w-0 flex-1 p-5 @2xl:flex-none @4xl:min-w-32">
              <Label>{fact.label}</Label>
              <div className="mt-1 truncate text-sm">{fact.value}</div>
            </div>
          ))}
        </div>
        <div className="@2xl:w-80">
          {run ? (
            <RunLink run={run} />
          ) : (
            <div className="p-5">
              <Label>Last deployed</Label>
              <div className="mt-1 text-sm">{lastDeployed ? <Time date={lastDeployed} now={now} /> : "Never"}</div>
            </div>
          )}
        </div>
      </div>
    </Card>
  );
}

function RunLink({ run }: { run: LiveRun }) {
  let current = run.steps.findIndex((s) => s.state !== "done");
  if (current === -1) current = run.steps.length;
  const step = run.steps[current];
  const failed = step?.state === "failed";
  const value = step?.usual && step.seconds !== undefined ? Math.min(95, (step.seconds / step.usual) * 100) : 50;
  const times = `${formatDuration(run.seconds)} so far${run.left !== undefined ? `, about ${formatDuration(run.left)} left` : ""}`;
  return (
    <RouterLink
      to={run.to}
      className={cx(
        "block h-full p-5 transition-colors duration-100 ease-out hover:bg-row-hover",
        "rounded-b-[7px] @2xl:rounded-bl-none @2xl:rounded-r-[7px]",
        "focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus",
      )}
    >
      <Label>
        <RunningIcon aria-hidden className="size-3.5 shrink-0 animate-spin" />
        <span className="font-medium text-fg">#{run.number}</span>
        <span className="sr-only">in progress:</span>
      </Label>
      <p className="mt-1 truncate text-ui font-medium">{run.title}</p>
      <SegmentedProgress
        className="mt-2"
        steps={run.steps.map((s) => s.name)}
        current={current}
        currentValue={value}
        failed={failed}
      />
      <p className="mt-2 text-xs text-muted tabular-nums">{times}</p>
    </RouterLink>
  );
}
