import type { ReactNode } from "react";
import { Link as RouterLink } from "react-router";
import { cx } from "./cx";
import { ExternalIcon, OpenIcon, type Icon } from "./icons";
import { statusLooks, type StatusKind } from "./StatusLabel";

type LinkRowProps = {
  children: ReactNode;
  className?: string;
} & ({ icon: Icon; status?: never } | { status: StatusKind; icon?: never }) & ({ to: string; href?: never } | { href: string; to?: never });

// The ring sits inside the row, since its neighbours would cover one drawn
// outside; the first and last rows round their fills to the card's corners.
const rowClass =
  "group flex h-11 items-center gap-3 border-line px-4 text-ui sm:px-5 text-fg transition-colors duration-100 ease-out [&+&]:border-t first:rounded-t-[7px] last:rounded-b-[7px] hover:bg-row-hover focus-visible:rounded-md focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus";

/**
 * Give `to` for a page in the app; `href` leaves the app, opens a new tab and
 * ends in the external arrow instead.
 */
export function LinkRow({ icon, status, to, href, className, children }: LinkRowProps) {
  const { icon: Icon, iconClass, word } = status ? statusLooks[status] : { icon, iconClass: "text-muted", word: "" };
  const content = (
    <>
      <Icon aria-hidden className={cx("size-4 shrink-0", iconClass)} />
      <span className={cx("min-w-0 flex-1 truncate", word)}>{children}</span>
      {href !== undefined ? (
        <>
          <ExternalIcon aria-hidden className="size-3.5 shrink-0 text-muted" />
          <span className="sr-only">(opens in a new tab)</span>
        </>
      ) : (
        <OpenIcon aria-hidden className="size-3.5 shrink-0 text-muted" />
      )}
    </>
  );
  if (to !== undefined) {
    return (
      <RouterLink to={to} className={cx(rowClass, className)}>
        {content}
      </RouterLink>
    );
  }
  return (
    <a href={href} target="_blank" rel="noreferrer" className={cx(rowClass, className)}>
      {content}
    </a>
  );
}
