import { useState } from "react";
import type { Server } from "../../api";
import { Button } from "../../components/Button";
import { Card, CardFooter, CardHeader } from "../../components/Card";
import { Link } from "../../components/Link";
import { LogLines } from "../../components/LogLines";
import { StatusLabel } from "../../components/StatusLabel";
import { t } from "../../lang";
import { networkRows } from "./network";
import { logLines } from "./upkeep";

const serversAtFirst = 6;

export function NetworkCard({ server, servers, list }: { server: Server; servers: Pick<Server, "id" | "name">[]; list: string }) {
  const [all, setAll] = useState(false);
  const rows = networkRows(server.network, servers);
  if (rows.length === 0) return null;
  const { problem, output } = server.network ?? {};
  return (
    <Card>
      <CardHeader title={t("Private network")}>{server.connected ? <span className="font-mono">{server.networkAddress}</span> : t("As last reported")}</CardHeader>
      {problem && (
        <div className="border-b border-line">
          <div className="flex min-h-14 items-center gap-3 px-4 py-2.5 sm:px-5">
            <p className="min-w-0 flex-1 text-ui">
              {problem.message} {t("deploykit keeps trying.")}
            </p>
            <StatusLabel kind="error" className="shrink-0">
              {t("Failed")}
            </StatusLabel>
          </div>
          {output && <LogLines lines={logLines(output)} follow aria-label={t("{item}, output", { item: t("Private network") })} className="max-h-48 border-t border-line" />}
        </div>
      )}
      <ul>
        {rows.slice(0, all ? undefined : serversAtFirst).map((row) => (
          <li key={row.id} className="flex h-11 items-center gap-3 border-b text-ui border-line px-4 last:border-b-0 sm:px-5">
            <span className="min-w-0 flex-1 truncate">
              <Link to={`${list}/${row.id}`} className="font-mono">
                {row.name}
              </Link>
            </span>
            <StatusLabel kind={row.status.kind} className="shrink-0">
              {row.status.label}
            </StatusLabel>
          </li>
        ))}
      </ul>
      {rows.length > serversAtFirst && (
        <CardFooter>
          <Button onClick={() => setAll(!all)}>{all ? t("Show fewer") : t("{n, plural, other {Show all #}}", { n: rows.length })}</Button>
        </CardFooter>
      )}
    </Card>
  );
}
