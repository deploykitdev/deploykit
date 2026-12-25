import { useId } from "react";
import type { AgentRelease, Server } from "../../api";
import { Card, CardHeader } from "../../components/Card";
import { LogLines } from "../../components/LogLines";
import { StatusLabel } from "../../components/StatusLabel";
import { SwitchControl } from "../../components/Switch";
import { t } from "../../lang";
import { canUpgrade } from "./agent";
import { baselineRows, type BaselineRow } from "./baseline";
import { logLines } from "./upkeep";

export function BaselineCard({ server, release, admin, now, onSecurityUpdates }: { server: Server; release?: AgentRelease; admin: boolean; now: Date; onSecurityUpdates?: (on: boolean) => void }) {
  const rows = baselineRows(server, now);
  return (
    <Card>
      <CardHeader title={t("Kept by deploykit")}>{rows.length > 0 && !server.connected && t("As last reported")}</CardHeader>
      {rows.length > 0 ? (
        <ul>
          {rows.map((row) => (
            <BaselineItemRow
              key={row.item}
              row={row}
              setting={admin && row.item === "security_updates" && row.supported ? { on: server.securityUpdates, onChange: onSecurityUpdates } : undefined}
            />
          ))}
        </ul>
      ) : (
        <p className="px-4 py-3 text-ui text-muted sm:px-5">
          {canUpgrade(server, release)
            ? t("Once its agent is upgraded, deploykit keeps Docker, security updates and the clock in order here.")
            : t("The agent hasn't reported yet.")}
        </p>
      )}
    </Card>
  );
}

function BaselineItemRow({ row, setting }: { row: BaselineRow; setting?: { on: boolean; onChange?: (on: boolean) => void } }) {
  const id = useId();
  return (
    <li className="border-b border-line last:border-b-0">
      <div className="flex min-h-14 items-center gap-3 px-4 py-2.5 sm:px-5">
        <div className="min-w-0 flex-1">
          <p id={`${id}-title`} className="text-ui font-medium">
            {row.title}
          </p>
          <p id={`${id}-notes`} className="mt-0.5 text-xs text-muted">
            {row.notes.join(" ")}
          </p>
        </div>
        {(!setting || !row.settled) && (
          <StatusLabel kind={row.status.kind} className="shrink-0">
            {row.status.label}
          </StatusLabel>
        )}
        {setting && <SwitchControl checked={setting.on} onCheckedChange={setting.onChange} aria-labelledby={`${id}-title`} aria-describedby={`${id}-notes`} />}
      </div>
      {row.output && <LogLines lines={logLines(row.output)} follow aria-label={t("{item}, output", { item: row.title })} className="max-h-48 border-t border-line" />}
    </li>
  );
}
