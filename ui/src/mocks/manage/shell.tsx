import type { ReactNode } from "react";
import { buttonClass, IconButton } from "../../components/Button";
import { cx } from "../../components/cx";
import { ExternalIcon, MoreIcon } from "../../components/icons";
import { Link } from "../../components/Link";
import { useShellHeader } from "../../pages/Shell";
import { at, type App } from "../data";
import { appHeader, usePaths } from "../routes";
import { AppIcon } from "./AppIcon";

const since = at(11, 38);
/** The one open problem, in the same words everywhere it appears. */
export const realtimeProblem = { title: <><Mono>realtime</Mono> is unhealthy</>, since };

export function Shell({ app, tab, children }: { app?: App; tab: string; children: ReactNode }) {
  const paths = usePaths();
  useShellHeader(app ? appHeader(paths, app, tab) : null);
  return <>{children}</>;
}

export function AppTitle({ app }: { app: App }) {
  return (
    <span className="flex items-center gap-3">
      <AppIcon app={app} />
      {app.name}
    </span>
  );
}

export function Columns({ main, side, className }: { main: ReactNode; side: ReactNode; className?: string }) {
  return (
    <div className={`mt-6 grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_400px] ${className ?? ""}`}>
      <div className="flex min-w-0 flex-col gap-6">{main}</div>
      <div className="flex min-w-0 flex-col gap-6">{side}</div>
    </div>
  );
}

export function Mono({ children }: { children: ReactNode }) {
  return <span className="font-mono">{children}</span>;
}

/** DomainLink is an address people can visit; quiet steps it back under a row title, and bare drops the arrow where a long list would repeat it. */
export function DomainLink({ domain, quiet, bare }: { domain: string; quiet?: boolean; bare?: boolean }) {
  return (
    <Link href={`https://${domain}`} target="_blank" rel="noreferrer" className={cx("inline-flex min-w-0 items-center gap-1 font-mono font-normal!", quiet && "text-muted! hover:text-fg!")}>
      <span className="truncate">{domain}</span>
      {!bare && <ExternalIcon aria-hidden className="size-3.5 shrink-0 text-muted" />}
    </Link>
  );
}

export function OpenAppButton({ domain, children }: { domain: string; children: ReactNode }) {
  return (
    <a href={`https://${domain}`} target="_blank" rel="noreferrer" className={buttonClass({ variant: "primary" })}>
      {children}
      <ExternalIcon aria-hidden />
    </a>
  );
}

export function MoreActions({ of }: { of: string }) {
  return <IconButton icon={MoreIcon} label={`More actions for ${of}`} variant="secondary" />;
}
