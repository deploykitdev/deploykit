import type { ReactNode } from "react";
import type { ServerMetrics } from "../../api";
import { CapacityBar } from "../../components/CapacityBar";
import { ConnectionStrip } from "../../components/ConnectionStrip";
import { Card, CardBody, CardHeader } from "../../components/Card";
import { SkeletonGroup, SkeletonText } from "../../components/Skeleton";
import { Stat } from "../../components/Stat";
import { Time } from "../../components/Time";
import { WideSparkline } from "../../components/WideSparkline";
import { formatClock } from "../../format";
import { t } from "../../lang";
import { diskGrowth, percent, rate, readingsTime, size, written, type DiskGrowth, type UsagePeriod } from "./usage";
import { STRIP_SECONDS, type Usage } from "./useUsage";

const grid =
  "grid grid-cols-2 *:min-w-0 *:border-line max-lg:[&>*:nth-child(even)]:border-l max-lg:[&>*:nth-child(n+3)]:border-t lg:grid-cols-4 lg:[&>*+*]:border-l [&>*>:last-child]:mt-auto [&>*>:last-child]:pt-4 max-sm:*:px-4";

function cpuLabel(period: UsagePeriod) {
  if (period === "live") return t("CPU over the last 2 minutes");
  return period === "day" ? t("CPU over the last 24 hours") : t("CPU over the last 7 days");
}

function networkLabel(period: UsagePeriod) {
  if (period === "live") return t("Network over the last 2 minutes");
  return period === "day" ? t("Network over the last 24 hours") : t("Network over the last 7 days");
}

const cpuShare = (cpu: number) => `${Math.round(cpu * 100)}%`;

function cpuPeak(readings: ServerMetrics[]) {
  return t("Peak {percent}%", { percent: Math.round(Math.max(...readings.map((r) => r.cpuPeak)) * 100) });
}

function diskPeriod(free: number, growth: DiskGrowth | undefined) {
  if (!growth) return t("{amount} free", { amount: written(size(free)) });
  const amount = written(size(growth.bytesPerDay));
  if (growth.daysLeft === 0) return t("Full within a day, growing {amount} a day", { amount });
  return t("Full in {n, plural, one {# day} other {# days}}, growing {amount} a day", { n: growth.daysLeft, amount });
}

export function UsageCard({ usage, now }: { usage: Usage; now?: Date }) {
  const { readings, period, updating, week = [], error, retry } = usage;
  const last = readings?.at(-1);
  const paused = retry && retry.downFor < STRIP_SECONDS;
  let header: ReactNode;
  if (last && updating) header = t("Live, last 2 minutes");
  else if (last && !paused) header = <Time date={new Date(last.time)} seconds={period === "live"} now={now} label={(time) => t("As of {time}", { time })} />;
  let body: ReactNode;
  if (last && readings) {
    const title = (first: number, final: number) => readingsTime(readings[first], readings[final], period, now);
    const network = readings.map((r) => r.networkInPerSecond + r.networkOutPerSecond);
    const memory = size(last.memoryUsed);
    const disk = size(last.diskUsed);
    const traffic = rate(last.networkInPerSecond + last.networkOutPerSecond);
    const memoryTotal = written(size(last.memoryTotal));
    const diskTotal = written(size(last.diskTotal));
    body = (
      <div className={grid}>
        <Stat
          label={t("CPU")}
          value={cpuShare(last.cpu)}
          comparison={{ text: t("of {n} vCPU", { n: last.cores }) }}
          period={cpuPeak(readings)}
        >
          <WideSparkline
            label={cpuLabel(period)}
            data={readings.map((r) => r.cpu)}
            title={title}
            format={cpuShare}
            note={period === "live" ? undefined : (first, final) => cpuPeak(readings.slice(first, final + 1))}
          />
        </Stat>
        <Stat
          label={t("Memory")}
          value={memory.value}
          unit={memory.unit}
          comparison={{ text: t("of {amount}", { amount: memoryTotal }) }}
          period={t("{amount} free", { amount: written(size(last.memoryTotal - last.memoryUsed)) })}
        >
          <CapacityBar label={t("{used} of {total} used", { used: written(memory), total: memoryTotal })} used={percent(last.memoryUsed, last.memoryTotal)} />
        </Stat>
        <Stat
          label={t("Disk")}
          value={disk.value}
          unit={disk.unit}
          comparison={{ text: t("of {amount}", { amount: diskTotal }) }}
          period={diskPeriod(last.diskTotal - last.diskUsed, diskGrowth(week))}
        >
          <CapacityBar label={t("{used} of {total} used", { used: written(disk), total: diskTotal })} used={percent(last.diskUsed, last.diskTotal)} />
        </Stat>
        <Stat
          label={t("Network")}
          value={traffic.value}
          unit={traffic.unit}
          period={t("{inbound} in, {outbound} out", { inbound: written(rate(last.networkInPerSecond)), outbound: written(rate(last.networkOutPerSecond)) })}
        >
          <WideSparkline label={networkLabel(period)} data={network} title={title} format={(bytes) => written(rate(bytes))} />
        </Stat>
      </div>
    );
  } else if (error || readings) {
    body = <CardBody className="text-ui text-muted">{error ? error.message : updating ? t("Waiting for the first reading.") : t("No readings from the last 7 days.")}</CardBody>;
  } else {
    body = (
      <SkeletonGroup label={t("Loading usage")} className={grid}>
        {[t("CPU"), t("Memory"), t("Disk"), t("Network")].map((label) => (
          <Stat key={label} label={label} value={<SkeletonText size="metric" width={72} />} period={<SkeletonText size="xs" width={96} />}>
            <div className="h-8" />
          </Stat>
        ))}
      </SkeletonGroup>
    );
  }
  return (
    <Card>
      <CardHeader title={t("Usage")}>{header}</CardHeader>
      {last && paused && <ConnectionStrip asOf={formatClock(new Date(last.time), { seconds: true })} retryIn={retry.retryIn} onRetry={retry.retryNow} />}
      {body}
    </Card>
  );
}
