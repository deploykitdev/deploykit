import type { ReactNode } from "react";
import { BackLink } from "../../../components/BackLink";
import { Card, CardHeader } from "../../../components/Card";
import { AlertsIcon, BranchIcon, MembersIcon, SettingsIcon, StorageIcon, type Icon } from "../../../components/icons";
import { KeyValueList } from "../../../components/KeyValueList";
import { LinkRow } from "../../../components/LinkRow";
import { PageHeader } from "../../../components/PageHeader";
import { SectionNavPage } from "../../../components/SectionNav";
import { Time } from "../../../components/Time";
import { useShellHeader } from "../../../pages/Shell";
import { now } from "../../data";
import { usePaths } from "../../routes";
import { Columns, Mono } from "../../manage/shell";
import { members, settingsTeam } from "./fixtures";
import {
  BackupDefaultsCard,
  ChannelsCard,
  DeleteTeamCard,
  DestinationsCard,
  EventsCard,
  InvitationsCard,
  MembersCard,
  order,
  RolesCard,
  sections,
  SourceCards,
  TeamCard,
  type SectionKey,
} from "./sections";

// Four ways to move between the team's settings: A puts the sections in the
// header's tabs, B stacks them on one page, C lists them on an index with a
// page each, and D, the one the app uses, lists them beside the page.

const icons: Record<SectionKey, Icon> = {
  general: SettingsIcon,
  members: MembersIcon,
  source: BranchIcon,
  storage: StorageIcon,
  notifications: AlertsIcon,
};

function SectionBody({ section, narrow }: { section: SectionKey; narrow?: boolean }) {
  switch (section) {
    case "general":
      return (
        <div className="mt-6 flex flex-col gap-6">
          <TeamCard />
          <DeleteTeamCard />
        </div>
      );
    case "members":
      // Beside a SectionNav the column is too narrow for a side card.
      return narrow ? (
        <div className="mt-6 flex flex-col gap-6">
          <MembersCard />
          <InvitationsCard />
        </div>
      ) : (
        <Columns main={<><MembersCard /><InvitationsCard /></>} side={<RolesCard />} />
      );
    case "source":
      return (
        <div className="mt-6 flex flex-col gap-6">
          <SourceCards />
        </div>
      );
    case "storage":
      return (
        <div className="mt-6 flex flex-col gap-6">
          <DestinationsCard />
          <BackupDefaultsCard />
        </div>
      );
    case "notifications":
      return (
        <div className="mt-6 flex flex-col gap-6">
          <ChannelsCard />
          <EventsCard />
        </div>
      );
  }
}

export function SettingsTabs({ section }: { section: SectionKey }) {
  const base = usePaths().settings;
  const tabs = order.map((key) => ({ label: sections[key].title, to: base + sections[key].path }));
  useShellHeader({
    scope: { name: "Settings", to: base },
    kind: "page",
    tabs,
    tabsLabel: "Settings",
    current: base + sections[section].path,
  });
  const s = sections[section];
  return (
    <>
      <PageHeader title={s.title} facts={s.facts} actions={s.action} />
      <SectionBody section={section} />
    </>
  );
}

function Region({ id, title, help, children }: { id: string; title: string; help: ReactNode; children: ReactNode }) {
  return (
    <section id={id} aria-labelledby={`${id}-title`} className="grid gap-x-6 gap-y-4 border-line pt-12 [&+&]:mt-12 [&+&]:border-t lg:grid-cols-[280px_minmax(0,1fr)]">
      <div>
        <h2 id={`${id}-title`} className="text-base font-semibold">
          {title}
        </h2>
        <p className="mt-1 text-ui text-muted">{help}</p>
      </div>
      <div className="flex min-w-0 flex-col gap-6">{children}</div>
    </section>
  );
}

export function SettingsLongPage() {
  return (
    <>
      <PageHeader title="Settings" facts={[settingsTeam.name, `${members.length} members`]} />
      <div className="mt-2">
        <Region id="general" title="General" help="The team's name, its ID and the time zone every time on screen uses.">
          <TeamCard />
        </Region>
        <Region id="members" title="Members" help="Who is in the team and what each of them can do.">
          <MembersCard title="Members" />
          <InvitationsCard />
        </Region>
        <Region id="source" title="Source control" help="Where apps built from a repository come from, and what triggers a deployment.">
          <SourceCards titled />
        </Region>
        <Region id="storage" title="Backup storage" help="Buckets that hold the apps' backups, and the defaults new apps start with.">
          <DestinationsCard />
          <BackupDefaultsCard primary={false} />
        </Region>
        <Region id="notifications" title="Notifications" help="Where problems are sent, and which ones.">
          <ChannelsCard title="Channels" />
          <EventsCard />
        </Region>
        <Region id="delete" title="Delete team" help="For when the team is done.">
          <DeleteTeamCard />
        </Region>
      </div>
    </>
  );
}

export function SettingsIndex() {
  const base = usePaths().settings;
  return (
    <>
      <PageHeader title="Settings" facts={[settingsTeam.name, `${members.length} members`]} />
      <Columns
        main={
          <Card>
            {order.map((key) => (
              <LinkRow key={key} icon={icons[key]} to={base + sections[key].path}>
                <span className="flex items-center gap-3">
                  <span className="w-36 shrink-0 font-medium">{sections[key].title}</span>
                  <span className="truncate text-muted">{sections[key].summary}</span>
                </span>
              </LinkRow>
            ))}
          </Card>
        }
        side={
          <Card>
            <CardHeader title="Team" />
            <KeyValueList
              className="px-5 py-2"
              items={[
                { label: "Name", value: settingsTeam.name },
                { label: "Team ID", value: <Mono>{settingsTeam.id}</Mono> },
                { label: "Owner", value: "Marta Reis" },
                { label: "Time zone", value: settingsTeam.timeZone },
                { label: "Created", value: <Time date={settingsTeam.created} now={now} /> },
              ]}
            />
          </Card>
        }
      />
    </>
  );
}

export function SettingsSubPage({ section }: { section: SectionKey }) {
  const base = usePaths().settings;
  const s = sections[section];
  return (
    <>
      <PageHeader back={<BackLink to={base}>Settings</BackLink>} title={s.title} facts={s.facts} actions={s.action} />
      <SectionBody section={section} />
    </>
  );
}

export function SettingsSectionNav({ section }: { section: SectionKey }) {
  const base = usePaths().settings;
  const s = sections[section];
  return (
    <SectionNavPage
      aria-label="Settings"
      current={base + s.path}
      sections={order.map((key) => ({
        label: sections[key].title,
        to: base + sections[key].path,
        icon: icons[key],
      }))}
    >
      <PageHeader title={s.title} documentTitle={[s.title, "Settings"]} facts={s.facts} actions={s.action} />
      <SectionBody section={section} narrow />
    </SectionNavPage>
  );
}

export function SettingsSection({ section }: { section: SectionKey }) {
  const s = sections[section];
  return (
    <>
      <PageHeader title={s.title} documentTitle={[s.title, "Settings"]} facts={s.facts} actions={s.action} />
      <SectionBody section={section} narrow />
    </>
  );
}
