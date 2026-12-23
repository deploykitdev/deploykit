import { Menu as BaseMenu } from "@base-ui/react/menu";
import type { ReactNode, RefObject } from "react";
import { Link as RouterLink } from "react-router";
import { IconButton } from "./Button";
import { cx } from "./cx";
import { AlertsIcon, ErrorIcon, SuccessIcon, UnreachableIcon, WarningIcon } from "./icons";
import { Menu, MenuPopup, MenuTrigger } from "./Menu";
import { Tooltip } from "./Tooltip";

export type Notification = {
  id: string;
  kind: "success" | "warning" | "error" | "unreachable";
  title: ReactNode;
  where: ReactNode;
  time: string;
  fullTime: string;
  dateTime: string;
  unread?: boolean;
  to: string;
};

const kinds = {
  success: { icon: SuccessIcon, className: "text-success" },
  warning: { icon: WarningIcon, className: "text-warning" },
  error: { icon: ErrorIcon, className: "text-error" },
  unreachable: { icon: UnreachableIcon, className: "text-error" },
};

type NotificationsMenuProps = {
  /** Newest first. */
  notifications: Notification[];
  open?: boolean;
  /** Where the open menu mounts; the body by default. */
  container?: HTMLElement | RefObject<HTMLElement | null> | null;
};

function UnreadDot({ className }: { className?: string }) {
  return <span aria-hidden className={cx("size-1.5 shrink-0 rounded-full bg-fg", className)} />;
}

export function NotificationsMenu({ notifications, open, container }: NotificationsMenuProps) {
  const unread = notifications.some((n) => n.unread);
  return (
    <Menu open={open} modal={open === undefined ? undefined : false}>
      <span className="relative inline-flex">
        <MenuTrigger
          render={<IconButton icon={AlertsIcon} label="Notifications" aria-label={unread ? "Notifications, some unread" : "Notifications"} />}
        />
        {unread && <UnreadDot className="pointer-events-none absolute top-[7px] right-[7px] ring-2 ring-frame" />}
      </span>
      <MenuPopup container={container} align="end" aria-label="Notifications" className="w-[360px] p-0">
        <div className="flex h-11 items-center border-b border-float-line px-3.5 text-sm font-semibold">Notifications</div>
        {notifications.length === 0 ? (
          <p className="px-3.5 py-8 text-center text-ui text-muted">Nothing new. Problems and finished work show up here.</p>
        ) : (
          <div className="max-h-[min(28rem,var(--available-height))] overflow-y-auto p-1">
            {notifications.map((n) => {
              const kind = kinds[n.kind];
              return (
                <BaseMenu.LinkItem
                  key={n.id}
                  render={<RouterLink to={n.to} />}
                  className="group flex cursor-default select-none items-start gap-2.5 rounded px-2.5 py-2 outline-none data-highlighted:bg-float-hover"
                >
                  <kind.icon aria-hidden className={cx("mt-0.5 size-4 shrink-0", kind.className)} />
                  <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                    <span className="truncate text-ui text-fg">{n.title}</span>
                    <span className="flex gap-3 truncate text-xs text-muted group-data-highlighted:text-muted-float">
                      <span className="truncate">{n.where}</span>
                      <Tooltip content={n.fullTime}>
                        <time dateTime={n.dateTime} className="shrink-0">
                          {n.time}
                        </time>
                      </Tooltip>
                    </span>
                  </span>
                  {n.unread && (
                    <>
                      <UnreadDot className="mt-1.5" />
                      <span className="sr-only">Unread</span>
                    </>
                  )}
                </BaseMenu.LinkItem>
              );
            })}
          </div>
        )}
      </MenuPopup>
    </Menu>
  );
}
