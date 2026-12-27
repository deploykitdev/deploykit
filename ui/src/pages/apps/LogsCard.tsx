import { useMemo, useState } from "react";
import type { AppLogLine } from "../../api";
import { Card, CardHeader } from "../../components/Card";
import { LogLines } from "../../components/LogLines";
import { Select } from "../../components/Select";
import { SkeletonGroup, SkeletonText } from "../../components/Skeleton";
import { t } from "../../lang";
import { plainText } from "./logs";
import type { AppLogsState } from "./useAppLogs";

const every = "*";

export function LogsCard({ logs, containers, connected, live }: { logs: AppLogsState; containers: string[]; connected: boolean; live: boolean }) {
  const [chosen, setChosen] = useState(every);
  const names = [...new Set([...containers, ...(logs.lines ?? []).map((line) => line.container)])].sort();
  const several = names.length > 1;
  return (
    <Card>
      <CardHeader title={t("Logs")}>
        {several && (
          <Select
            aria-label={t("Service")}
            className="w-44"
            value={chosen}
            onValueChange={(name) => setChosen(name ?? every)}
            options={[{ value: every, label: t("All services") }, ...names.map((name) => ({ value: name, label: <span className="font-mono">{name}</span> }))]}
          />
        )}
      </CardHeader>
      <Lines logs={logs} container={chosen} named={several && chosen === every} connected={connected} live={live} />
    </Card>
  );
}

function Lines({ logs: { lines, error }, container, named, connected, live }: { logs: AppLogsState; container: string; named: boolean; connected: boolean; live: boolean }) {
  const shown = useMemo(() => {
    const written = (line: AppLogLine) => (named ? `${line.container}: ${plainText(line.text)}` : plainText(line.text));
    return lines?.filter((line) => container === every || line.container === container).map((line) => ({ time: new Date(line.time), text: written(line) }));
  }, [lines, container, named]);

  if (shown?.length) {
    return <LogLines key={container} lines={shown} live={live && connected} follow aria-label={t("Latest log lines")} className="max-h-96 rounded-b-[7px] max-sm:rounded-none" />;
  }
  if (connected && !lines && !error) {
    return (
      <SkeletonGroup label={t("Loading the logs")} className="flex flex-col gap-1 px-4 py-4 sm:px-5">
        <SkeletonText width="70%" />
        <SkeletonText width="45%" />
      </SkeletonGroup>
    );
  }
  return <p className="px-4 py-4 text-ui text-muted sm:px-5">{!connected ? t("Logs show while the server is connected.") : lines ? t("Nothing printed yet.") : error?.message}</p>;
}
