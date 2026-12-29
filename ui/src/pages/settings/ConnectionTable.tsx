import type { ReactNode } from "react";
import { Link as RouterLink } from "react-router";
import { AppLogo } from "../../components/AppLogo";
import { Button } from "../../components/Button";
import { Card, CardHeader } from "../../components/Card";
import { cx } from "../../components/cx";
import { ActionCell, ActionHeader, Cell, DataTable, foldCell, foldTitle, HeaderCell, Row, RowTitle, TableBody, TableHead } from "../../components/DataTable";
import { SkeletonGroup, SkeletonText } from "../../components/Skeleton";
import { StatusLabel, type StatusKind } from "../../components/StatusLabel";
import { t } from "../../lang";

const connectionCell = cx(foldTitle, "sm:w-2/3 sm:max-w-0");

export function connectionCount(n: number) {
  return n > 0 ? t("{n, plural, one {# connection} other {# connections}}", { n }) : t("None connected yet");
}

export function ConnectionTable({ children }: { children: ReactNode }) {
  return (
    <Card>
      <DataTable>
        <ConnectionsHead />
        <TableBody>{children}</TableBody>
      </DataTable>
    </Card>
  );
}

export function ConnectionTableSkeleton() {
  return (
    <Card>
      <SkeletonGroup label={t("Loading connections")}>
        <DataTable aria-hidden>
          <ConnectionsHead />
          <TableBody>
            {[32, 40].map((w) => (
              <Row key={w}>
                <Cell className={connectionCell}>
                  <SkeletonText size="sm" width={`${w}%`} />
                  <SkeletonText size="xs" width={`${w - 12}%`} className="mt-0.5" />
                </Cell>
                <Cell className={foldCell}>
                  <SkeletonText width={72} />
                </Cell>
                <Cell />
              </Row>
            ))}
          </TableBody>
        </DataTable>
      </SkeletonGroup>
    </Card>
  );
}

function ConnectionsHead() {
  return (
    <TableHead className={foldCell}>
      <HeaderCell>{t("Connection")}</HeaderCell>
      <HeaderCell className={foldCell}>{t("Connected")}</HeaderCell>
      <ActionHeader />
    </TableHead>
  );
}

export type ConnectionTrouble = { status: StatusKind; word: string };

export function ConnectionRow({
  name,
  to,
  provider,
  logo,
  connected,
  trouble,
  menu,
}: {
  name: string;
  to?: string;
  provider: string;
  logo?: string;
  connected: ReactNode;
  trouble?: ConnectionTrouble;
  menu: ReactNode;
}) {
  const troubleLabel = (size?: "sm") =>
    trouble && (
      <StatusLabel kind={trouble.status} size={size}>
        {trouble.word}
      </StatusLabel>
    );
  return (
    <Row>
      <Cell className={connectionCell}>
        <span className="flex min-w-0 items-center gap-3">
          <AppLogo name={provider} template={logo} />
          <RowTitle
            title={
              to ? (
                <RouterLink to={to} className="rounded-sm underline-offset-2 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus">
                  {name}
                </RouterLink>
              ) : (
                name
              )
            }
            meta={name !== provider ? [provider] : undefined}
            folded={
              trouble
                ? [troubleLabel("sm"), provider]
                : [
                    provider,
                    <>
                      {t("Connected")} {connected}
                    </>,
                  ]
            }
          />
        </span>
      </Cell>
      <Cell className={cx(foldCell, "whitespace-nowrap")}>{troubleLabel() ?? connected}</Cell>
      <ActionCell label={t("Actions for {name}", { name })}>{menu}</ActionCell>
    </Row>
  );
}

export type ConnectOption = { key: string; title: string; logo?: string; about?: string };

export function ConnectCard({ title, options, empty, onConnect }: { title: string; options: ConnectOption[]; empty?: string; onConnect: (key: string) => void }) {
  return (
    <Card>
      <CardHeader title={title} />
      {options.length > 0 ? (
        <ul>
          {options.map((o) => (
            <li key={o.key} className="flex min-h-14 items-center gap-3 border-line px-4 py-2 sm:px-5 [&+&]:border-t">
              <AppLogo name={o.title} template={o.logo} />
              <RowTitle title={o.title} meta={o.about ? [o.about] : undefined} className="flex-1" />
              <Button size="sm" onClick={() => onConnect(o.key)} aria-label={t("Connect {provider}", { provider: o.title })}>
                {t("Connect")}
              </Button>
            </li>
          ))}
        </ul>
      ) : (
        <p className="px-4 py-4 text-ui text-muted sm:px-5">{empty}</p>
      )}
    </Card>
  );
}
