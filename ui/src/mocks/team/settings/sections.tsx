import type { ReactNode } from "react";
import { AppLogo } from "../../../components/AppLogo";
import { Avatar } from "../../../components/Avatar";
import { Badge } from "../../../components/Badge";
import { Button, IconButton } from "../../../components/Button";
import { Card, CardFooter, CardHeader } from "../../../components/Card";
import { CopyField } from "../../../components/CopyField";
import { cx } from "../../../components/cx";
import { ActionCell, ActionHeader, Cell, DataTable, foldCell, foldTitle, HeaderCell, Row, RowTitle, TableBody, TableHead } from "../../../components/DataTable";
import { Field } from "../../../components/Field";
import { FormSection } from "../../../components/FormSection";
import { AddIcon, MoreIcon } from "../../../components/icons";
import { Input } from "../../../components/Input";
import { Select } from "../../../components/Select";
import { StatusLabel } from "../../../components/StatusLabel";
import { Switch } from "../../../components/Switch";
import { Time } from "../../../components/Time";
import { now } from "../../data";
import { Mono } from "../../manage/shell";
import {
  channels,
  destinations,
  events,
  gitHosts,
  invitations,
  members,
  otherGitHosts,
  roleLabel,
  roles,
  settingsTeam,
  type Connection,
  type Offer,
} from "./fixtures";

// The content of each settings section, the same in every navigation
// variant: only the page around it changes.

export type SectionKey = "general" | "members" | "source" | "storage" | "notifications";

const plural = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

const expired = invitations.filter((i) => i.expired).length;

export const sections: Record<SectionKey, { title: string; path: string; facts: ReactNode[]; summary: string; action?: ReactNode }> = {
  general: {
    title: "General",
    path: "",
    facts: [settingsTeam.name, <>Created <Time date={settingsTeam.created} now={now} /></>],
    summary: "Name, team ID and time zone",
  },
  members: {
    title: "Members",
    path: "/members",
    facts: [plural(members.length, "member"), plural(invitations.length, "invitation"), expired > 0 && `${expired} expired`],
    summary: `${plural(members.length, "member")}, ${plural(invitations.length, "invitation")}`,
    action: (
      <Button variant="primary" icon={AddIcon}>
        Invite member
      </Button>
    ),
  },
  source: {
    title: "Source control",
    path: "/source-control",
    facts: [gitHosts.map((g) => g.name).join(", "), "14 repositories"],
    summary: "GitHub, 14 repositories",
  },
  storage: {
    title: "Backup storage",
    path: "/storage",
    facts: [plural(destinations.length, "destination"), `${destinations.reduce((n, d) => n + d.usedGB, 0).toFixed(1)} GB stored`],
    summary: destinations.map((d) => d.name).join(", "),
  },
  notifications: {
    title: "Notifications",
    path: "/notifications",
    facts: [plural(channels.length, "channel"), `${events.flatMap((g) => g.items).filter((e) => e.on).length} events on`],
    summary: channels.map((c) => c.name).join(", "),
    action: (
      <Button variant="primary" icon={AddIcon}>
        Add channel
      </Button>
    ),
  },
};

export const order: SectionKey[] = ["general", "members", "source", "storage", "notifications"];

export function TeamCard({ primary = true }: { primary?: boolean }) {
  return (
    <Card>
      <FormSection title="Team" description="How the team appears to its members, in the header and in emails.">
        <Field label="Name">
          <Input defaultValue={settingsTeam.name} className="max-w-sm" />
        </Field>
        <Field label="Team ID" hint="For the API and when you write to support.">
          <CopyField value={settingsTeam.id} copyLabel="Copy team ID" className="max-w-sm" />
        </Field>
      </FormSection>
      <FormSection title="Time zone" description="Schedules, the activity calendar and every time on screen use it.">
        <Field label="Time zone">
          <Select
            defaultValue={settingsTeam.timeZone}
            className="max-w-sm"
            options={[
              { value: "Europe/Lisbon", label: "Europe/Lisbon, UTC+0" },
              { value: "Europe/Berlin", label: "Europe/Berlin, UTC+1" },
              { value: "UTC", label: "UTC" },
            ]}
          />
        </Field>
      </FormSection>
      <CardFooter note="Changes show for every member at once.">
        <Button variant={primary ? "primary" : "secondary"}>Save changes</Button>
      </CardFooter>
    </Card>
  );
}

export function DeleteTeamCard() {
  return (
    <Card>
      <FormSection title="Delete team" description="This can't be undone.">
        <p className="max-w-96 text-ui">
          Deletes {settingsTeam.name}'s 8 apps, their backups and deploykit's agent on its 3 servers. The servers themselves stay at Hetzner and keep
          billing until you delete them there.
        </p>
        <div>
          <Button variant="danger">Delete team</Button>
        </div>
      </FormSection>
    </Card>
  );
}

export function MembersCard({ title }: { title?: ReactNode }) {
  return (
    <Card>
      {title && <CardHeader title={title} />}
      <DataTable>
        <TableHead className={foldCell}>
          <HeaderCell>Member</HeaderCell>
          <HeaderCell className={foldCell}>Role</HeaderCell>
          <HeaderCell className={foldCell}>Joined</HeaderCell>
          <HeaderCell className={foldCell}>Last active</HeaderCell>
          <ActionHeader />
        </TableHead>
        <TableBody>
          {members.map((m) => (
            <Row key={m.email}>
              <Cell className={foldTitle}>
                <span className="flex items-center gap-3">
                  <Avatar name={m.name} size={32} />
                  <RowTitle title={m.you ? <>{m.name} <span className="font-normal text-muted">(you)</span></> : m.name} meta={[m.email]} folded={[roleLabel(m.role), m.email]} />
                </span>
              </Cell>
              <Cell className={foldCell}>
                {m.role === "owner" ? (
                  <span className="px-2.5">Owner</span>
                ) : (
                  <Select
                    aria-label={`Role of ${m.name}`}
                    defaultValue={m.role}
                    className="w-32"
                    options={roles.filter((r) => r.value !== "owner").map((r) => ({ value: r.value, label: r.label, hint: r.can }))}
                  />
                )}
              </Cell>
              <Cell className={foldCell}>
                <Time date={m.joined} now={now} />
              </Cell>
              <Cell className={foldCell}>{m.you ? "Now" : <Time date={m.active} now={now} />}</Cell>
              <ActionCell label={`More actions for ${m.name}`} />
            </Row>
          ))}
        </TableBody>
      </DataTable>
      <CardFooter note={`Showing ${members.length} of ${members.length} members`} />
    </Card>
  );
}

export function InvitationsCard() {
  return (
    <Card>
      <CardHeader title="Invitations" />
      <DataTable>
        <TableHead className={foldCell}>
          <HeaderCell>Email</HeaderCell>
          <HeaderCell className={foldCell}>Status</HeaderCell>
          <HeaderCell className={foldCell}>Role</HeaderCell>
          <HeaderCell className={foldCell}>Invited</HeaderCell>
          <ActionHeader />
        </TableHead>
        <TableBody>
          {invitations.map((i) => (
            <Row key={i.email}>
              <Cell className={foldTitle}>
                <RowTitle
                  title={i.email}
                  folded={[i.expired ? <StatusLabel kind="warning" size="sm">Expired</StatusLabel> : "Pending", roleLabel(i.role), <>Invited by {i.by}</>]}
                />
              </Cell>
              <Cell className={foldCell}>
                {i.expired ? (
                  <StatusLabel kind="warning">Expired</StatusLabel>
                ) : (
                  <span className="text-muted">Pending</span>
                )}
                <p className="text-xs text-muted">
                  {i.expired ? "Ended" : "Ends"} <Time date={i.expires} now={now} />
                </p>
              </Cell>
              <Cell className={foldCell}>{roleLabel(i.role)}</Cell>
              <Cell className={foldCell}>
                <Time date={i.sent} now={now} /> <span className="text-muted">by {i.by}</span>
              </Cell>
              <ActionCell label={`More actions for ${i.email}`}>
                <span className="flex justify-end gap-1">
                  {i.expired && <Button size="sm">Resend</Button>}
                  <IconButton icon={MoreIcon} label={`More actions for ${i.email}`} size="sm" />
                </span>
              </ActionCell>
            </Row>
          ))}
        </TableBody>
      </DataTable>
    </Card>
  );
}

export function RolesCard() {
  return (
    <Card>
      <CardHeader title="Roles" />
      <ul>
        {roles.map((r) => (
          <li key={r.value} className="flex h-14 items-center border-line px-4 sm:px-5 [&+&]:border-t">
            <RowTitle title={r.label} meta={[r.can]} />
          </li>
        ))}
      </ul>
    </Card>
  );
}

function ConnectionsCard({ title, items, what }: { title?: ReactNode; items: Connection[]; what: string }) {
  return (
    <Card>
      {title && <CardHeader title={title} />}
      <DataTable>
        <TableHead className={foldCell}>
          <HeaderCell>{what}</HeaderCell>
          <HeaderCell className={foldCell}>Status</HeaderCell>
          <HeaderCell className={foldCell}>Used for</HeaderCell>
          <HeaderCell className={foldCell}>Added</HeaderCell>
          <ActionHeader />
        </TableHead>
        <TableBody>
          {items.map((c) => (
            <Row key={c.name}>
              <Cell className={foldTitle}>
                <span className="flex items-center gap-3">
                  <AppLogo name={c.name} template={c.logo} />
                  <RowTitle
                    title={c.name}
                    meta={[<Mono>{c.account}</Mono>]}
                    folded={[
                      c.problem ? <StatusLabel kind="error" size="sm">{c.problem.label}</StatusLabel> : <StatusLabel kind="healthy" size="sm">Connected</StatusLabel>,
                      !c.problem && c.facts[0],
                    ]}
                  />
                </span>
              </Cell>
              <Cell className={foldCell}>
                {c.problem ? (
                  <>
                    <StatusLabel kind="error">{c.problem.label}</StatusLabel>
                    <p className="text-xs text-muted">
                      Since <Time date={c.problem.since} now={now} />
                    </p>
                  </>
                ) : (
                  <StatusLabel kind="healthy">Connected</StatusLabel>
                )}
              </Cell>
              <Cell className={foldCell}>
                <p>{c.facts[0]}</p>
                {c.facts[1] && <p className="text-xs text-muted">{c.facts[1]}</p>}
              </Cell>
              <Cell className={foldCell}>
                <p>
                  <Time date={c.added} now={now} />
                </p>
                <p className="text-xs text-muted">by {c.by}</p>
              </Cell>
              <ActionCell label={`More actions for ${c.name}`}>
                <span className="flex justify-end gap-1">
                  {c.problem && <Button size="sm">{c.problem.fix}</Button>}
                  <IconButton icon={MoreIcon} label={`More actions for ${c.name}`} size="sm" />
                </span>
              </ActionCell>
            </Row>
          ))}
        </TableBody>
      </DataTable>
    </Card>
  );
}

function OffersCard({ title, items, note }: { title: ReactNode; items: Offer[]; note?: ReactNode }) {
  return (
    <Card>
      <CardHeader title={title} />
      <ul>
        {items.map((o) => (
          <li key={o.name} className="flex h-14 items-center gap-3 border-line px-4 sm:px-5 [&+&]:border-t">
            <AppLogo name={o.name} template={o.logo} />
            <RowTitle title={o.name} meta={[o.note]} className="flex-1" />
            <Button size="sm">Connect</Button>
          </li>
        ))}
      </ul>
      {note && <CardFooter note={note} className="justify-start" />}
    </Card>
  );
}

export function SourceCards({ titled }: { titled?: boolean }) {
  return (
    <>
      <ConnectionsCard title={titled ? "Connected" : undefined} items={gitHosts} what="Git host" />
      <OffersCard title="Add a Git host" items={otherGitHosts} note="Apps from a public repository or a Docker image need no Git host." />
    </>
  );
}

export function DestinationsCard() {
  return (
    <Card>
      <CardHeader title="Destinations">
        <Button size="sm" icon={AddIcon}>
          Add destination
        </Button>
      </CardHeader>
      <DataTable>
        <TableHead className={foldCell}>
          <HeaderCell>Destination</HeaderCell>
          <HeaderCell className={foldCell}>Status</HeaderCell>
          <HeaderCell className={foldCell}>Holds</HeaderCell>
          <HeaderCell align="right" className={foldCell}>Stored</HeaderCell>
          <ActionHeader />
        </TableHead>
        <TableBody>
          {destinations.map((d) => (
            <Row key={d.name}>
              <Cell className={foldTitle}>
                <span className="flex items-center gap-3">
                  <AppLogo name={d.where} template={d.logo} />
                  <RowTitle mono title={d.name} meta={[d.where]} folded={[<StatusLabel kind="healthy" size="sm">Last write <Time date={d.last} now={now} /></StatusLabel>, `${d.usedGB} GB`]} />
                </span>
              </Cell>
              <Cell className={foldCell}>
                <StatusLabel kind="healthy">
                  Last write <Time date={d.last} now={now} />
                </StatusLabel>
              </Cell>
              <Cell className={foldCell}>
                <p className="flex items-center gap-2">
                  {d.holds}
                  {d.isDefault && <Badge>Default</Badge>}
                </p>
                <p className="text-xs text-muted">{plural(d.apps, "app")}</p>
              </Cell>
              <Cell align="right" className={foldCell}>{d.usedGB} GB</Cell>
              <ActionCell label={`More actions for ${d.name}`} />
            </Row>
          ))}
        </TableBody>
      </DataTable>
    </Card>
  );
}

export function BackupDefaultsCard({ primary = true }: { primary?: boolean }) {
  return (
    <Card>
      <FormSection title="Defaults for new apps" description="Each app can change these on its Backups tab.">
        <div className="grid max-w-xl gap-4 sm:grid-cols-2">
          <Field label="Schedule">
            <Select
              defaultValue="nightly"
              options={[
                { value: "hourly", label: "Every hour" },
                { value: "nightly", label: "Every night at 03:00" },
                { value: "weekly", label: "Every Sunday at 03:00" },
              ]}
            />
          </Field>
          <Field label="Keep for">
            <Select
              defaultValue="14"
              options={[
                { value: "7", label: "7 days" },
                { value: "14", label: "14 days" },
                { value: "30", label: "30 days" },
              ]}
            />
          </Field>
        </div>
        <Field label="Destination" hint="northwind-offsite gets a weekly copy of whatever lands here.">
          <Select
            defaultValue="northwind-backups"
            className="max-w-xl"
            options={destinations.map((d) => ({ value: d.name, label: d.name }))}
          />
        </Field>
      </FormSection>
      <CardFooter note="Changes apply to apps installed from now on.">
        <Button variant={primary ? "primary" : "secondary"}>Save changes</Button>
      </CardFooter>
    </Card>
  );
}

export function ChannelsCard({ title = "Channels", action }: { title?: ReactNode; action?: ReactNode }) {
  return (
    <Card>
      {title && <CardHeader title={title}>{action}</CardHeader>}
      <DataTable>
        <TableHead className={foldCell}>
          <HeaderCell>Channel</HeaderCell>
          <HeaderCell className={foldCell}>Sends to</HeaderCell>
          <HeaderCell className={foldCell}>Last message</HeaderCell>
          <ActionHeader />
        </TableHead>
        <TableBody>
          {channels.map((c) => (
            <Row key={c.name}>
              <Cell className={foldTitle}>
                <RowTitle title={c.name} folded={[c.mono ? <Mono>{c.target}</Mono> : c.target]} />
              </Cell>
              <Cell className={cx(foldCell, c.mono && "font-mono text-xs")}>{c.target}</Cell>
              <Cell className={cx(foldCell, "text-muted")}>{c.last}</Cell>
              <ActionCell label={`More actions for ${c.name}`}>
                <span className="flex justify-end gap-1">
                  <Button size="sm" className="max-sm:hidden">
                    Send test
                  </Button>
                  <IconButton icon={MoreIcon} label={`More actions for ${c.name}`} size="sm" />
                </span>
              </ActionCell>
            </Row>
          ))}
        </TableBody>
      </DataTable>
    </Card>
  );
}

export function EventsCard() {
  return (
    <Card>
      <CardHeader title="Events">
        <span className="max-sm:hidden">Sent to every channel; a switch applies at once</span>
      </CardHeader>
      {events.map((g) => (
        <FormSection key={g.group} title={g.group}>
          {g.items.map((e) => (
            <Switch key={e.label} label={e.label} hint={e.hint} defaultChecked={e.on} />
          ))}
        </FormSection>
      ))}
    </Card>
  );
}
