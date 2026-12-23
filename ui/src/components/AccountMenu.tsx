import { Menu as BaseMenu } from "@base-ui/react/menu";
import { useId, type RefObject } from "react";
import { Avatar } from "./Avatar";
import { cx } from "./cx";
import { SettingsIcon, SignOutIcon } from "./icons";
import { Menu, MenuItem, MenuLinkItem, MenuPopup, MenuSeparator, MenuTrigger } from "./Menu";
import { segmentClass, segmentTrack } from "./Segmented";
import { setTheme, useTheme, type Theme } from "../theme";

type AccountMenuProps = {
  user: { name: string; email: string; avatarUrl?: string };
  settingsTo: string;
  onSignOut: () => void;
  open?: boolean;
  /** Where the open menu mounts; the body by default. */
  container?: HTMLElement | RefObject<HTMLElement | null> | null;
};

const themes: { value: Theme; label: string }[] = [
  { value: "light", label: "Light" },
  { value: "dark", label: "Dark" },
  { value: "system", label: "System" },
];

export function AccountMenu({ user, settingsTo, onSignOut, open, container }: AccountMenuProps) {
  const theme = useTheme();
  const themeLabel = useId();
  return (
    <Menu open={open} modal={open === undefined ? undefined : false}>
      <MenuTrigger
        render={
          <button type="button" aria-label={`Account: ${user.name}`} className="focus-ring inline-flex size-8 items-center justify-center rounded-full">
            <Avatar name={user.name} src={user.avatarUrl} />
          </button>
        }
      />
      <MenuPopup container={container} align="end" className="w-72">
        <div className="flex flex-col px-2 py-1.5">
          <span className="truncate text-ui font-medium">{user.name}</span>
          <span className="truncate text-xs text-muted">{user.email}</span>
        </div>
        <MenuSeparator />
        <div className="flex items-center justify-between gap-3 py-1 pl-2">
          <span id={themeLabel} className="text-ui">
            Theme
          </span>
          {/* Menu radio items, so the arrow keys reach them like the other items. */}
          <BaseMenu.RadioGroup value={theme} onValueChange={(v) => setTheme(v as Theme)} aria-labelledby={themeLabel} className={segmentTrack}>
            {themes.map((t) => (
              <BaseMenu.RadioItem
                key={t.value}
                value={t.value}
                closeOnClick={false}
                className={cx(segmentClass(), "data-highlighted:text-fg")}
              >
                {t.label}
              </BaseMenu.RadioItem>
            ))}
          </BaseMenu.RadioGroup>
        </div>
        <MenuSeparator />
        <MenuLinkItem to={settingsTo} icon={SettingsIcon}>
          Account settings
        </MenuLinkItem>
        <MenuItem icon={SignOutIcon} onClick={onSignOut}>
          Sign out
        </MenuItem>
      </MenuPopup>
    </Menu>
  );
}
