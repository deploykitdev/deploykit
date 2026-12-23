import { at, daysAgo, team } from "../../data";

export const settingsTeam = {
  ...team,
  id: "team_01jf8x2m7q4w9t3k6v0r5n8b2c",
  timeZone: "Europe/Lisbon",
  created: daysAgo(454),
};

export type Role = "owner" | "admin" | "member";

export const roles: { value: Role; label: string; can: string }[] = [
  { value: "owner", label: "Owner", can: "Everything, and deleting the team" },
  { value: "admin", label: "Admin", can: "Servers, providers and members" },
  { value: "member", label: "Member", can: "Install, deploy and watch apps" },
];

export const roleLabel = (r: Role) => roles.find((x) => x.value === r)!.label;

export type Member = { name: string; email: string; role: Role; joined: Date; active: Date; you?: boolean };

export const members: Member[] = [
  { name: "Marta Reis", email: "marta@northwind.dev", role: "owner", joined: daysAgo(454), active: at(13, 2), you: true },
  { name: "Rui Costa", email: "rui@northwind.dev", role: "admin", joined: daysAgo(388), active: at(11, 40) },
  { name: "Inês Duarte", email: "ines@northwind.dev", role: "member", joined: daysAgo(96), active: daysAgo(1, 17, 20) },
  { name: "Ana Lopes", email: "ana@northwind.dev", role: "member", joined: daysAgo(31), active: daysAgo(6, 9, 15) },
];

export type Invitation = { email: string; role: Role; by: string; sent: Date; expires: Date; expired?: boolean };

/** Expired first: it needs a person. */
export const invitations: Invitation[] = [
  { email: "joana@studiolume.com", role: "member", by: "Rui Costa", sent: daysAgo(9), expires: daysAgo(2), expired: true },
  { email: "tomas@northwind.dev", role: "member", by: "Marta Reis", sent: daysAgo(1, 16, 5), expires: daysAgo(-6, 16, 5) },
];

export type Connection = {
  /** The logo's key in serviceLogos. */
  logo: string;
  name: string;
  account: string;
  facts: string[];
  by: string;
  added: Date;
  problem?: { label: string; since: Date; fix: string };
};

export type Offer = { logo: string; name: string; note: string };

export const gitHosts: Connection[] = [
  {
    logo: "github",
    name: "GitHub",
    account: "northwind-dev",
    facts: ["14 repositories", "Pushes to main deploy"],
    by: "Marta Reis",
    added: daysAgo(454, 11, 20),
  },
];

export const otherGitHosts: Offer[] = [
  { logo: "gitlab", name: "GitLab", note: "gitlab.com or your own" },
  { logo: "bitbucket", name: "Bitbucket", note: "Bitbucket Cloud" },
  { logo: "gitea", name: "Gitea", note: "Your own instance" },
];

export type Destination = {
  logo: string;
  name: string;
  where: string;
  usedGB: number;
  apps: number;
  last: Date;
  holds: string;
  isDefault?: boolean;
};

export const destinations: Destination[] = [
  { logo: "hetzner", name: "northwind-backups", where: "Hetzner Object Storage, fsn1", usedGB: 41.2, apps: 6, last: at(3, 0), holds: "Nightly backups", isDefault: true },
  { logo: "backblaze", name: "northwind-offsite", where: "Backblaze B2, eu-central-003", usedGB: 112.6, apps: 6, last: daysAgo(3, 4, 0), holds: "A weekly copy of every backup" },
];

export type Channel = { logo?: string; name: string; target: string; mono?: boolean; last: string };

export const channels: Channel[] = [
  { name: "Email", target: "Owners and admins, 2 people", last: "09:12" },
  { logo: "slack", name: "Slack", target: "#ops-alerts in Northwind", last: "09:12" },
  { name: "Webhook", target: "https://hooks.northwind.dev/deploykit", mono: true, last: "12:58, 200 OK" },
];

export const events: { group: string; items: { label: string; hint?: string; on: boolean }[] }[] = [
  {
    group: "Apps",
    items: [
      { label: "An app fails its health check", hint: "After three failed checks in a row, about 90 seconds.", on: true },
      { label: "A deployment fails", on: true },
      { label: "A deployment finishes", on: false },
      { label: "An update is available", hint: "For apps from the catalog, once a week.", on: false },
    ],
  },
  {
    group: "Servers",
    items: [
      { label: "A server is unreachable", on: true },
      { label: "Disk or memory passes 80%", on: true },
    ],
  },
  {
    group: "Backups",
    items: [
      { label: "A backup fails", on: true },
      { label: "A destination stops accepting writes", on: true },
    ],
  },
];
