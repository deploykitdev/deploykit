import { at, daysAgo } from "../data";

export type Session = { device: string; client: string; signedIn: Date; active: Date; current?: boolean };

// Addresses from the documentation ranges, read as the server sees them:
// IPv6 by its /64.
export const sessions: Session[] = [
  { device: "Chrome on macOS", client: "192.0.2.41", signedIn: daysAgo(14, 9, 12), active: at(13, 4), current: true },
  { device: "Safari on iPhone", client: "2001:db8:4f2a:1c00::/64", signedIn: daysAgo(3, 22, 40), active: at(7, 51) },
  { device: "Firefox on Ubuntu", client: "198.51.100.7", signedIn: daysAgo(41, 11, 5), active: daysAgo(9, 16, 20) },
];

export type Passkey = { name: string; where: string; created: Date; used?: Date };

export const passkeys: Passkey[] = [
  { name: "MacBook Pro", where: "iCloud Keychain", created: daysAgo(40, 9, 30), used: at(9, 12) },
  { name: "YubiKey 5C", where: "Security key", created: daysAgo(120), used: daysAgo(18, 14, 5) },
];

export type Login = { logo: string; name: string; account?: string; since?: Date; used?: Date };

export const logins: Login[] = [
  { logo: "github", name: "GitHub", account: "marta-reis", since: daysAgo(200), used: daysAgo(2, 8, 40) },
  { logo: "google", name: "Google" },
  { logo: "gitlab", name: "GitLab" },
];

/** The teams the person owns, which need another owner before the account can go. */
export const ownedTeams = ["Northwind"];
