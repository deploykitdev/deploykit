import type { FormEvent, ReactNode } from "react";
import { ApiError } from "../api";
import { Alert } from "./Alert";
import { useDocumentTitle } from "./documentTitle";
import { AppLogo } from "./AppLogo";
import { Button } from "./Button";
import { BranchIcon } from "./icons";
import { LogoMark } from "./Logo";

// The page's top edge, shared by the form and the wall so they start level.
// The form keeps it on every page, whatever it holds.
const top = "pt-[max(64px,calc(50vh-260px))]";

export function AuthLayout({
  title,
  documentTitle,
  subtitle,
  children,
}: {
  title: string;
  /** The browser tab's name, when the heading says more than a tab needs. */
  documentTitle?: string;
  subtitle?: ReactNode;
  children: ReactNode;
}) {
  useDocumentTitle(documentTitle ?? title);
  return (
    <div className="grid min-h-screen bg-surface lg:grid-cols-2">
      <main className={`flex flex-col items-center px-6 pb-16 ${top}`}>
        <div className="w-full max-w-[400px]">
          <LogoMark size={44} />
          <h1 className="mt-6 text-2xl/8 font-semibold tracking-[-0.015em]">{title}</h1>
          {subtitle && <p className="mt-1.5 text-sm text-muted">{subtitle}</p>}
          <div className="mt-8">{children}</div>
        </div>
      </main>
      <AppWall />
    </div>
  );
}

export function AuthForm({
  error,
  action,
  busyAction,
  pending,
  note,
  onSubmit,
  children,
}: {
  error?: ApiError | null;
  action: string;
  busyAction: string;
  pending?: boolean;
  note?: ReactNode;
  onSubmit?: (event: FormEvent<HTMLFormElement>) => void;
  children: ReactNode;
}) {
  return (
    <>
      <form onSubmit={onSubmit} noValidate className="flex flex-col gap-5">
        {error && <AuthError error={error} />}
        {children}
        <Button type="submit" variant="primary" size="xl" busy={pending} busyLabel={busyAction} className="mt-1 w-full">
          {action}
        </Button>
      </form>
      {note && <p className="mt-6 text-sm text-muted">{note}</p>}
    </>
  );
}

function AuthError({ error }: { error: ApiError }) {
  return <Alert status={error.status === 429 ? "warning" : "error"} title={error.message} />;
}

// The order spreads colour evenly, and the marks that keep their colour in
// dark alternate with those that turn white. scale evens out the marks'
// weight.
const wall: { slug: string; scale?: number }[] = [
  { slug: "plausible", scale: 0.95 },
  { slug: "penpot", scale: 1.1 },
  { slug: "supabase" },
  { slug: "vaultwarden", scale: 0.95 },
  { slug: "grafana" },
  { slug: "outline" },
  { slug: "n8n", scale: 1.2 },
  { slug: "umami", scale: 0.92 },
  { slug: "gitea", scale: 1.1 },
  { slug: "listmonk", scale: 0.84 },
  { slug: "uptime-kuma" },
  { slug: "immich", scale: 0.9 },
  { slug: "minio", scale: 1.18 },
];

function AppWall() {
  return (
    <aside className={`hidden flex-col items-center border-l border-line bg-inset px-10 pb-8 lg:flex ${top}`}>
      <div>
        <ul aria-hidden className="grid w-fit grid-cols-5 gap-4 xl:gap-5">
          {wall.map(({ slug, scale }) => (
            <li key={slug}>
              <AppLogo name={slug} template={slug} size="wall" scale={scale} />
            </li>
          ))}
          <li className="col-span-2 flex items-center gap-2.5 rounded-[13.5px] border border-line bg-surface px-3 shadow-e1 xl:gap-3 xl:rounded-[16.5px] xl:px-4">
            <AppLogo name="storefront" size="lg" className="border-transparent! bg-inset! shadow-none! xl:size-12 xl:rounded-[9px] xl:text-base" />
            <span className="flex flex-col gap-1 font-mono">
              <span className="text-ui font-medium text-fg xl:text-sm">storefront</span>
              <span className="flex items-center gap-1 text-xs text-muted">
                <BranchIcon aria-hidden className="size-3.5" />
                main
              </span>
            </span>
          </li>
        </ul>
        <h2 className="mt-10 text-base font-semibold">Your apps and your code, on servers you own.</h2>
        <p className="mt-1 max-w-[424px] text-sm text-balance text-muted xl:max-w-none">
          Install open-source apps like Plausible in one click, or push a repository.
        </p>
      </div>
    </aside>
  );
}
