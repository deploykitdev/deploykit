import type { ReactNode } from "react";
import { Badge } from "../../components/Badge";
import { AppLogo } from "../../components/AppLogo";
import { Button, IconButton } from "../../components/Button";
import { Card, CardFooter, CardHeader } from "../../components/Card";
import { ActionCell, ActionHeader, Cell, DataTable, foldCell, foldTitle, HeaderCell, Row, RowTitle, TableBody, TableHead } from "../../components/DataTable";
import { Field } from "../../components/Field";
import { FormSection } from "../../components/FormSection";
import { AddIcon, MoreIcon } from "../../components/icons";
import { Input } from "../../components/Input";
import { PageHeader } from "../../components/PageHeader";
import { PasswordInput } from "../../components/PasswordInput";
import { Radio, RadioGroup } from "../../components/RadioGroup";
import { SectionNavPage } from "../../components/SectionNav";
import { Time } from "../../components/Time";
import { accountOrder, accountPath, accountSections, type AccountKey } from "../../pages/account/sections";
import { useShell } from "../../pages/Shell";
import { setTheme, useTheme, type Theme } from "../../theme";
import { now } from "../data";
import { logins, ownedTeams, passkeys, sessions } from "./fixtures";

const plural = (n: number, one: string) => `${n} ${n === 1 ? one : `${one}s`}`;
const others = sessions.filter((s) => !s.current);

// What each section says about itself; its title, path and icon come from
// the list the built pages share.
const sections: Partial<Record<AccountKey, { facts?: ReactNode[]; action?: ReactNode }>> = {
  security: {
    facts: ["Password", plural(passkeys.length, "passkey"), ...logins.filter((l) => l.account).map((l) => l.name)],
  },
  sessions: {
    facts: [plural(sessions.length, "device") + " signed in"],
    action: others.length > 0 && <Button>Log out other devices</Button>,
  },
  appearance: { facts: ["Saved in this browser"] },
};

export function AccountSettings({ section }: { section: AccountKey }) {
  const all = accountSections();
  return (
    <SectionNavPage
      aria-label="Account"
      current={accountPath(section)}
      sections={accountOrder.map((key) => ({
        label: all[key].title,
        to: accountPath(key),
        icon: all[key].icon,
      }))}
    >
      <AccountSection section={section} />
    </SectionNavPage>
  );
}

export function AccountSection({ section }: { section: AccountKey }) {
  const { user } = useShell();
  const s = { ...accountSections()[section], ...sections[section] };
  return (
    <>
      <PageHeader title={s.title} documentTitle={[s.title, "Account"]} facts={section === "profile" ? [user.email] : s.facts} actions={s.action} />
      <div className="mt-6 flex flex-col gap-6">
        {section === "profile" && (
          <>
            <ProfileCard name={user.name} email={user.email} />
            <DeleteAccountCard />
          </>
        )}
        {section === "security" && (
          <>
            <PasswordCard email={user.email} />
            <PasskeysCard />
            <LoginsCard />
          </>
        )}
        {section === "sessions" && <SessionsCard />}
        {section === "appearance" && <AppearanceCard />}
      </div>
    </>
  );
}

function ProfileCard({ name, email }: { name: string; email: string }) {
  return (
    <Card>
      <FormSection title="You" description="How the people in your teams see you: in members lists, on deployments and in the activity.">
        <Field label="Name">
          <Input defaultValue={name} autoComplete="name" className="max-w-sm" />
        </Field>
        <Field label="Email" hint="For logging in and for alerts. A new address gets a link to confirm it first.">
          <Input type="email" defaultValue={email} autoComplete="email" className="max-w-sm" />
        </Field>
      </FormSection>
      <CardFooter>
        <Button variant="primary">Save changes</Button>
      </CardFooter>
    </Card>
  );
}

function DeleteAccountCard() {
  return (
    <Card>
      <FormSection title="Delete account" description="This can't be undone.">
        <p className="max-w-96 text-ui">
          Ends your sessions and removes you from your teams; what you deployed stays with them. You own {ownedTeams.join(" and ")}, so give it
          another owner or delete it first.
        </p>
        <div>
          <Button variant="danger">Delete account</Button>
        </div>
      </FormSection>
    </Card>
  );
}

function PasswordCard({ email }: { email: string }) {
  return (
    <Card>
      <FormSection title="Password" description="Changed 41 days ago. Use one you don't use anywhere else; a password manager can make one.">
        {/* For password managers, which file the new password under this address. */}
        <input type="email" autoComplete="username" value={email} readOnly hidden />
        <Field label="Current password">
          <PasswordInput autoComplete="current-password" className="max-w-sm" />
        </Field>
        <Field label="New password" hint="At least 12 characters.">
          <PasswordInput autoComplete="new-password" className="max-w-sm" />
        </Field>
      </FormSection>
      <CardFooter note="Logs you out on your other devices.">
        <Button variant="primary">Change password</Button>
      </CardFooter>
    </Card>
  );
}

function PasskeysCard() {
  return (
    <Card>
      <CardHeader title="Passkeys">
        <Button size="sm" icon={AddIcon}>
          Add passkey
        </Button>
      </CardHeader>
      <ul>
        {passkeys.map((k) => (
          <li key={k.name} className="flex h-14 items-center gap-3 border-line px-4 sm:px-5 [&+&]:border-t">
            <RowTitle
              title={k.name}
              meta={[k.where, k.used ? <>Used <Time date={k.used} now={now} /></> : "Never used", <>Added <Time date={k.created} now={now} /></>]}
              className="flex-1"
            />
            <IconButton icon={MoreIcon} label={`More actions for ${k.name}`} size="sm" className="-mr-1.5" />
          </li>
        ))}
      </ul>
      <CardFooter note="Log in with your fingerprint, face or a security key, with no password to type or leak." className="justify-start" />
    </Card>
  );
}

function LoginsCard() {
  return (
    <Card>
      <CardHeader title="Log in with" />
      <ul>
        {logins.map((l) => (
          <li key={l.name} className="flex h-14 items-center gap-3 border-line px-4 sm:px-5 [&+&]:border-t">
            <AppLogo name={l.name} template={l.logo} />
            <RowTitle
              title={l.name}
              meta={
                l.account
                  ? [<span className="font-mono">{l.account}</span>, l.used && <>Used <Time date={l.used} now={now} /></>]
                  : ["Not connected"]
              }
              className="flex-1"
            />
            {l.account ? <Button size="sm">Disconnect</Button> : <Button size="sm">Connect</Button>}
          </li>
        ))}
      </ul>
      <CardFooter note="Your email and password keep working beside them, so disconnecting never locks you out." className="justify-start" />
    </Card>
  );
}

function SessionsCard() {
  return (
    <Card>
      <DataTable>
        <TableHead className={foldCell}>
          <HeaderCell>Device</HeaderCell>
          <HeaderCell className={foldCell}>Last active</HeaderCell>
          <HeaderCell className={foldCell}>Signed in</HeaderCell>
          <ActionHeader />
        </TableHead>
        <TableBody>
          {sessions.map((s) => (
            <Row key={s.client}>
              <Cell className={foldTitle}>
                <RowTitle
                  title={
                    <span className="flex items-center gap-2">
                      {s.device}
                      {s.current && <Badge>This device</Badge>}
                    </span>
                  }
                  meta={[<span className="font-mono">{s.client}</span>]}
                  folded={[s.current ? "Active now" : <>Active <Time date={s.active} now={now} /></>, <span className="font-mono">{s.client}</span>]}
                />
              </Cell>
              <Cell className={foldCell}>{s.current ? "Now" : <Time date={s.active} now={now} />}</Cell>
              <Cell className={foldCell}>
                <Time date={s.signedIn} now={now} />
              </Cell>
              {/* The current device logs out from the account menu. */}
              <ActionCell label={`Log out ${s.device}`}>{!s.current && <Button size="sm">Log out</Button>}</ActionCell>
            </Row>
          ))}
        </TableBody>
      </DataTable>
      <CardFooter note="A device you haven't used for 30 days is logged out on its own." className="justify-start" />
    </Card>
  );
}

const themes: { value: Theme; label: string; hint?: string }[] = [
  { value: "system", label: "System", hint: "Matches your device, and follows it when it switches." },
  { value: "light", label: "Light" },
  { value: "dark", label: "Dark" },
];

function AppearanceCard() {
  const theme = useTheme();
  return (
    <Card>
      <FormSection title="Theme" description="Applies at once and is saved in this browser, the same choice as in the account menu.">
        <RadioGroup label="Theme" value={theme} onValueChange={(v) => setTheme(v as Theme)}>
          {themes.map((t) => (
            <Radio key={t.value} value={t.value} label={t.label} hint={t.hint} />
          ))}
        </RadioGroup>
      </FormSection>
    </Card>
  );
}
