import { useState } from "react";
import type { AgentInstall, Server } from "../../api";
import { Alert } from "../../components/Alert";
import { Button } from "../../components/Button";
import { Card, CardFooter, CardHeader } from "../../components/Card";
import { CodeBlock } from "../../components/CodeBlock";
import { mono, MonoText } from "../../components/MonoText";
import { Segmented } from "../../components/Segmented";
import { StatusLabel } from "../../components/StatusLabel";
import { Time } from "../../components/Time";
import { t } from "../../lang";
import { agentGraceMs, brought } from "./agent";

type Way = "online" | "offline" | "cloud-init";

export function AgentInstallCard({
  server,
  install,
  now,
  admin,
  reissuing,
  onReissue,
  defaultWay,
}: {
  server: Server;
  install?: AgentInstall;
  now: Date;
  admin: boolean;
  reissuing?: boolean;
  onReissue?: () => void;
  defaultWay?: Way;
}) {
  const expires = server.joinExpiresAt ? new Date(server.joinExpiresAt) : undefined;
  const expired = expires !== undefined && expires <= now;
  const reissue = admin && (
    <Button onClick={onReissue} busy={reissuing} busyLabel={t("Reissuing join")}>
      {t("Reissue join")}
    </Button>
  );
  if (!install && !brought(server)) {
    return (
      <Card>
        <CardHeader title={t("Install the agent")} />
        <div className="flex flex-col gap-4 p-5">
          <Alert status="warning" title={t("The agent didn't connect")}>
            {t("cloud-init was to install it within {n, plural, one {# minute} other {# minutes}} of creating the server.", { n: agentGraceMs / 60_000 })}
          </Alert>
          <p className="text-ui text-fg">
            <MonoText>
              {t("Reissue the join for an install command to run on {name} by hand. The join cloud-init was given stops working.", { name: mono(server.name) })}
            </MonoText>
          </p>
          {!admin && <p className="text-ui text-muted">{t("Owners and admins reissue joins.")}</p>}
        </div>
        {reissue && <CardFooter>{reissue}</CardFooter>}
      </Card>
    );
  }
  if (!install || expired) {
    return (
      <Card>
        <CardHeader title={t("Install the agent")}>{expires && (
            <Time date={expires} now={now} label={(time) => (expired ? t("Expired {time}", { time }) : t("Works until {time}", { time }))} />
          )}</CardHeader>
        <div className="flex flex-col gap-4 p-5">
          {expired ? (
            <Alert status="warning" title={t("The install command has expired")}>
              {t("Reissue the join for a new command; the old one no longer works.")}
            </Alert>
          ) : (
            <p className="text-ui text-fg">
              <MonoText>
                {t("{name} hasn't joined yet. The install command holds a secret, so deploykit shows it only once. Reissue the join for a new one; the old command stops working.", {
                  name: mono(server.name),
                })}
              </MonoText>
            </p>
          )}
          {!admin && <p className="text-ui text-muted">{t("Owners and admins reissue joins.")}</p>}
        </div>
        {reissue && <CardFooter>{reissue}</CardFooter>}
      </Card>
    );
  }
  return <InstallSteps server={server} install={install} expires={expires} now={now} defaultWay={defaultWay} />;
}

function InstallSteps({ server, install, expires, now, defaultWay }: { server: Server; install: AgentInstall; expires?: Date; now: Date; defaultWay?: Way }) {
  const online = Boolean(install.oneLiner);
  const [way, setWay] = useState<Way>(defaultWay ?? (online ? "online" : "offline"));
  const shown = !online && way === "online" ? "offline" : way;
  const ways = [
    ...(online ? [{ value: "online" as const, label: t("One-liner") }] : []),
    { value: "offline" as const, label: t("Offline") },
    { value: "cloud-init" as const, label: t("cloud-init") },
  ];
  const value = shown === "online" ? install.oneLiner! : shown === "offline" ? install.offlineOneLiner : install.cloudInit;
  return (
    <Card>
      <CardHeader title={t("Install the agent")}>
        {expires && <Time date={expires} now={now} label={(time) => t("Works until {time}", { time })} />}
      </CardHeader>
      <div className="flex flex-col gap-4 p-5">
        {!online && (
          <Alert status="info" title={t("Servers can't fetch the installer from deploykit")}>
            {t("deploykit has no address servers can download from, so this command carries the installer itself.")}
          </Alert>
        )}
        <p className="text-ui text-fg">
          <MonoText>{t("Run this on {name} as root. It installs the agent, which then connects to deploykit.", { name: mono(server.name) })}</MonoText>
        </p>
        <div className="flex flex-col gap-1.5">
          <Segmented aria-label={t("How to install")} options={ways} value={shown} onValueChange={setWay} className="self-start" />
          <CodeBlock
            key={shown}
            value={value}
            copyLabel={shown === "online" ? t("Copy install command") : shown === "offline" ? t("Copy offline install command") : t("Copy cloud-init")}
            maxLines={shown === "online" ? 4 : 8}
            className="mt-1.5"
          />
          <p className="text-xs text-muted">
            {shown === "online"
              ? t("Fetches the installer and the agent from deploykit.")
              : shown === "offline"
                ? t("Carries the installer, for a server that can't reach deploykit.")
                : t("Paste it as the user data when you create the server, and it installs the agent on first boot.")}
          </p>
        </div>
        <p className="text-ui text-muted">
          {server.securityUpdates
            ? t("From then on, deploykit keeps Docker running, the clock right and security updates installing on their own.")
            : t("From then on, deploykit keeps Docker running and the clock right. Security updates are up to you.")}
        </p>
      </div>
      <div className="flex h-11 items-center gap-2 rounded-b-[7px] border-t border-line bg-page px-4 sm:px-5 max-sm:rounded-none" role="status">
        <StatusLabel kind="running">{t("Waiting for the agent…")}</StatusLabel>
        <span className="text-ui text-muted max-sm:hidden">{t("This page updates once it connects.")}</span>
      </div>
    </Card>
  );
}
