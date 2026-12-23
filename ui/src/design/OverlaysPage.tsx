import { useEffect, useState, type ReactNode } from "react";
import { Button, buttonClass, IconButton } from "../components/Button";
import { CommandPalette, type PaletteItem } from "../components/CommandPalette";
import { CopyField } from "../components/CopyField";
import { cx } from "../components/cx";
import { DestructiveDialog, Dialog } from "../components/Dialog";
import {
  AddIcon,
  DeleteIcon,
  DeployIcon,
  InviteIcon,
  LogsIcon,
  MoreIcon,
  RebootIcon,
  RedeployIcon,
  ServerIcon,
  SettingsIcon,
  TerminalIcon,
  SiteIcon,
} from "../components/icons";
import { Field } from "../components/Field";
import { Input } from "../components/Input";
import { Kbd } from "../components/Kbd";
import { Menu, MenuGroup, MenuItem, MenuPopup, MenuSeparator, MenuTrigger } from "../components/Menu";
import { ToastProvider, useToast, type ToastOptions } from "../components/Toast";
import { Tooltip } from "../components/Tooltip";
import { Section, Specimen } from "./Specimen";

function Stage({ className, children }: { className?: string; children: (container: HTMLElement) => ReactNode }) {
  const [el, setEl] = useState<HTMLDivElement | null>(null);
  return (
    <div ref={setEl} className={cx("relative", className)}>
      {el && children(el)}
    </div>
  );
}

const pageStage = "overflow-hidden rounded-lg border border-line bg-page";

const mono = (s: string) => <span className="font-mono">{s}</span>;

function ServerMenu({ container, highlight }: { container: HTMLElement; highlight?: "logs" | "delete" }) {
  return (
    <Menu open modal={false}>
      <MenuTrigger render={<IconButton icon={MoreIcon} label="More actions" variant="secondary" />} />
      <MenuPopup container={container}>
        <MenuGroup label={mono("fra-web-1")}>
          <MenuItem icon={TerminalIcon} shortcut="t">
            Open terminal
          </MenuItem>
          <MenuItem icon={LogsIcon} shortcut="l" data-highlighted={highlight === "logs" ? "" : undefined}>
            View logs
          </MenuItem>
          <MenuItem icon={RedeployIcon} shortcut="r">
            Redeploy
          </MenuItem>
          <MenuItem icon={RebootIcon} disabled reason="A deployment is running">
            Reboot server
          </MenuItem>
          <MenuItem icon={SettingsIcon}>Server settings</MenuItem>
        </MenuGroup>
        <MenuSeparator />
        <MenuItem icon={DeleteIcon} destructive data-highlighted={highlight === "delete" ? "" : undefined}>
          Delete server
        </MenuItem>
      </MenuPopup>
    </Menu>
  );
}

const toasts: (ToastOptions & { id: string })[] = [
  {
    id: "g-ok",
    type: "success",
    title: <>Deployed {mono("storefront")}</>,
    description: "a41f9c2 is live for visitors.",
    timeout: 0,
  },
  {
    id: "g-fail",
    type: "error",
    title: <>Deploy of {mono("storefront")} failed</>,
    description: "The previous deployment is still live.",
    action: { label: "Open build log", onClick: () => {} },
  },
  {
    id: "g-down",
    type: "unreachable",
    title: <>{mono("nyc-db-1")} is unreachable</>,
    description: "No heartbeat since 12:58.",
    action: { label: "View server", onClick: () => {} },
  },
];

// The gallery's toasts, raised once with fixed ids so a second effect run
// updates them rather than adding more.
function GalleryToasts() {
  const toast = useToast();
  useEffect(() => {
    for (const t of toasts) toast.add(t);
  }, [toast]);
  return null;
}

function RaiseToasts() {
  const toast = useToast();
  return (
    <>
      <Button
        onClick={() =>
          toast.add({ type: "success", title: <>Restarted {mono("fra-web-1")}</>, description: "It answered its health check after 41s." })
        }
      >
        Raise a success
      </Button>
      <Button onClick={() => toast.add({ ...toasts[2], id: undefined })}>Raise an error</Button>
    </>
  );
}

const go = () => {};
const paletteItems: PaletteItem[] = [
  { id: "s-storefront", group: "Sites", label: "storefront", mono: true, icon: SiteIcon, meta: "storefront.northwind.dev", onSelect: go },
  { id: "s-docs", group: "Sites", label: "docs", mono: true, icon: SiteIcon, meta: "docs.northwind.dev", onSelect: go },
  { id: "v-fra", group: "Servers", label: "fra-web-1", mono: true, icon: ServerIcon, meta: "Frankfurt", onSelect: go },
  { id: "v-nyc", group: "Servers", label: "nyc-db-1", mono: true, icon: ServerIcon, meta: "New York", onSelect: go },
  { id: "a-deploy", group: "Actions", label: "Deploy storefront", icon: DeployIcon, onSelect: go },
  { id: "a-reboot", group: "Actions", label: "Reboot fra-web-1", icon: RebootIcon, onSelect: go },
  { id: "a-term", group: "Actions", label: "Open terminal on fra-web-1", icon: TerminalIcon, onSelect: go },
  { id: "a-add", group: "Actions", label: "Add server", icon: AddIcon, onSelect: go },
  { id: "a-invite", group: "Actions", label: "Invite to Northwind", icon: InviteIcon, onSelect: go },
];

const rebootCopy = {
  title: <>Reboot {mono("fra-web-1")}?</>,
  description: (
    <>
      It restarts and is back in about a minute. {mono("storefront")} doesn’t answer visitors until it is.
    </>
  ),
  actionLabel: "Reboot server",
};

const deleteCopy = {
  name: "nyc-db-1",
  title: <>Delete {mono("nyc-db-1")}?</>,
  description: "This deletes the server and its databases at Hetzner. Backups are kept for 7 days.",
  actionLabel: "Delete server",
};

function SiblingDialogs() {
  const [form, setForm] = useState(false);
  const [confirm, setConfirm] = useState(false);
  return (
    <>
      <Button icon={AddIcon} onClick={() => setForm(true)}>
        Create token
      </Button>
      <Dialog
        open={form}
        onOpenChange={setForm}
        title="Create token"
        description="It acts as you in all your organizations, from the deploykit CLI or a script."
        actionLabel="Create token"
        busy={confirm}
        onAction={() => setConfirm(true)}
      >
        <Field label="Name" hint="What it's for, so you can tell your tokens apart.">
          <Input placeholder="GitHub Actions deploy" />
        </Field>
      </Dialog>
      <Dialog
        open={confirm}
        onOpenChange={setConfirm}
        title="Confirm it's you"
        description="Enter your password to continue. You won't be asked again for 15 minutes."
        actionLabel="Confirm"
        onAction={() => {
          setConfirm(false);
          setForm(false);
        }}
      >
        <Field label="Password">
          <Input type="password" />
        </Field>
      </Dialog>
    </>
  );
}

function InteractiveOverlays() {
  const [palette, setPalette] = useState(false);
  return (
    <>
      <Specimen name="Menu" caption="press T, L or R while it is open">
        <Menu>
          <MenuTrigger render={<IconButton icon={MoreIcon} label="More actions" variant="secondary" />} />
          <MenuPopup>
            <MenuItem icon={TerminalIcon} shortcut="t">
              Open terminal
            </MenuItem>
            <MenuItem icon={LogsIcon} shortcut="l">
              View logs
            </MenuItem>
            <MenuItem icon={RedeployIcon} shortcut="r">
              Redeploy
            </MenuItem>
            <MenuSeparator />
            <MenuItem icon={DeleteIcon} destructive>
              Delete server
            </MenuItem>
          </MenuPopup>
        </Menu>
      </Specimen>
      <Specimen name="Dialog">
        <Dialog {...rebootCopy} trigger={<Button icon={RebootIcon}>Reboot server</Button>} />
      </Specimen>
      <Specimen name="Type to confirm">
        <DestructiveDialog {...deleteCopy} trigger={<Button variant="danger">Delete server</Button>} />
      </Specimen>
      <Specimen name="Stacked dialog" caption="Create opens a second dialog over the first">
        <SiblingDialogs />
      </Specimen>
      <Specimen name="Command palette" caption="or press ⌘K">
        <Button onClick={() => setPalette(true)}>Search or jump to</Button>
        <CommandPalette items={paletteItems} open={palette} onOpenChange={setPalette} />
      </Specimen>
      <Specimen name="Toast">
        <ToastProvider>
          <RaiseToasts />
        </ToastProvider>
      </Specimen>
    </>
  );
}

export default function OverlaysPage() {
  return (
    <>
      <Section title="Tooltip" description="Inverted, 12px, e2. Names icon buttons and gives full dates; never holds actions.">
        <Specimen name="Names an icon button" caption="every IconButton shows its label">
          <Stage className="flex h-20 w-44 items-end justify-center">
            {(c) => (
              <Tooltip content="Open terminal" open container={c}>
                <button type="button" aria-label="Open terminal" className={cx(buttonClass({ variant: "ghost" }), "size-8 px-0 [&_svg]:text-muted")}>
                  <TerminalIcon aria-hidden />
                </button>
              </Tooltip>
            )}
          </Stage>
        </Specimen>
        <Specimen name="Gives the full date" caption="on every time shown">
          <Stage className="flex h-20 w-64 items-end justify-center">
            {(c) => (
              <p className="text-ui text-muted">
                Started{" "}
                <Tooltip content="Tue 15 Dec 2026, 12:58:04 CET" open container={c}>
                  <time dateTime="2026-12-15T12:58:04+01:00" tabIndex={0} className="rounded focus-ring">
                    12:58
                  </time>
                </Tooltip>
              </p>
            )}
          </Stage>
        </Specimen>
        <Specimen name="Below" caption="when there is no room above">
          <Stage className="flex h-20 w-44 justify-center">
            {(c) => (
              <Tooltip content="More actions" open side="bottom" container={c}>
                <button type="button" aria-label="More actions" className={cx(buttonClass(), "size-8 px-0")}>
                  <MoreIcon aria-hidden />
                </button>
              </Tooltip>
            )}
          </Stage>
        </Specimen>
      </Section>

      <Section
        title="Menu"
        description="e2, 8px radius, 32px items: the actions on one thing. Destructive last after a separator; disabled stays in place and says why."
      >
        <Specimen name="Open" caption="group label, single-key shortcuts, a highlighted row">
          <Stage className="h-[300px] w-60">{(c) => <ServerMenu container={c} highlight="logs" />}</Stage>
        </Specimen>
        <Specimen name="Destructive, highlighted" caption="--error turns --error-fg">
          <Stage className="h-[300px] w-60">{(c) => <ServerMenu container={c} highlight="delete" />}</Stage>
        </Specimen>
      </Section>

      <Section title="Toast" description="Bottom right, 12px apart, e2. News only: success leaves after 5s, errors stay until closed.">
        <Specimen name="Success, error, unreachable" caption="newest nearest the corner; the action is a floating secondary button" wide>
          <Stage className={cx(pageStage, "h-[360px] w-full")}>
            {(c) => (
              <ToastProvider container={c}>
                <GalleryToasts />
              </ToastProvider>
            )}
          </Stage>
        </Specimen>
      </Section>

      <Section
        title="Dialog"
        description="e3 over the scrim, 12px radius. The action names the consequence; Cancel is a ghost to its left."
      >
        <Specimen name="Confirm a consequence" caption="focus starts on the action">
          <Stage className={cx(pageStage, "h-[280px] w-[472px]")}>{(c) => <Dialog {...rebootCopy} open container={c} />}</Stage>
        </Specimen>
        <Specimen name="Busy">
          <Stage className={cx(pageStage, "h-[280px] w-[472px]")}>
            {(c) => <Dialog {...rebootCopy} actionLabel="Rebooting" busy open container={c} />}
          </Stage>
        </Specimen>
        <Specimen name="Result" caption="what the action made, shown once; Done is the only way on">
          <Stage className={cx(pageStage, "h-[300px] w-[472px]")}>
            {(c) => (
              <Dialog title="GitHub Actions deploy created" description="Copy the token now. It won't be shown again." actionLabel="Done" result open container={c}>
                <Field label="Token">
                  <CopyField value="dkp_5JQ2W7XMBR4TNVK3HC6YDPQ7ZA" copyLabel="Copy token" />
                </Field>
              </Dialog>
            )}
          </Stage>
        </Specimen>
        <Specimen name="Type to confirm" caption="disabled until the name matches; focus starts on the field">
          <Stage className={cx(pageStage, "h-[340px] w-[472px]")}>{(c) => <DestructiveDialog {...deleteCopy} open container={c} />}</Stage>
        </Specimen>
        <Specimen name="Type to confirm, matched" caption="the only solid red button in the product">
          <Stage className={cx(pageStage, "h-[340px] w-[472px]")}>
            {(c) => <DestructiveDialog {...deleteCopy} defaultTyped="nyc-db-1" open container={c} />}
          </Stage>
        </Specimen>
      </Section>

      <Section title="CommandPalette" description="⌘K, 560px, e3. Grouped results, actions included; the matched part in full ink at 500.">
        <Specimen name="Searching" caption="“fra”: the first match is highlighted" wide>
          <Stage className={cx(pageStage, "h-[360px] w-[640px]")}>
            {(c) => <CommandPalette items={paletteItems} open defaultQuery="fra" container={c} />}
          </Stage>
        </Specimen>
        <Specimen name="Opened" caption="grouped; the list scrolls past 400px" wide>
          <Stage className={cx(pageStage, "h-[560px] w-[640px]")}>{(c) => <CommandPalette items={paletteItems} open container={c} />}</Stage>
        </Specimen>
        <Specimen name="No results" wide>
          <Stage className={cx(pageStage, "h-[260px] w-[640px]")}>
            {(c) => <CommandPalette items={paletteItems} open defaultQuery="billing" container={c} />}
          </Stage>
        </Specimen>
      </Section>

      <Section title="Try them" description="The same components, live.">
        <InteractiveOverlays />
        <Specimen name="Shortcut hint">
          <Kbd>⌘K</Kbd>
        </Specimen>
      </Section>
    </>
  );
}
