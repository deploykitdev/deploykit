import { Fragment, type ReactNode } from "react";
import { cx } from "./cx";
import { useDocumentTitle } from "./documentTitle";
import { MockedBadge, useMocked } from "./Mocked";

/**
 * Falsy items are skipped.
 */
export function Facts({ items, className }: { items: ReactNode[]; className?: string }) {
  const shown = items.filter((item) => item !== null && item !== undefined && item !== false && item !== "");
  return (
    <p className={cx("flex min-w-0 flex-wrap items-center gap-x-2 text-sm text-muted", className)}>
      {shown.map((item, i) => (
        <Fragment key={i}>
          {i > 0 && (
            <span aria-hidden className="select-none">
              ·
            </span>
          )}
          <span className="inline-flex min-w-0 items-center gap-1.5">{item}</span>
        </Fragment>
      ))}
    </p>
  );
}

export function PageHeader({
  title,
  documentTitle,
  mono,
  status,
  facts,
  back,
  actions,
  className,
}: {
  title: ReactNode;
  /** The browser tab's name, most specific first; title when left out and plain text. */
  documentTitle?: string | string[];
  mono?: boolean;
  status?: ReactNode;
  facts?: ReactNode[];
  back?: ReactNode;
  actions?: ReactNode;
  className?: string;
}) {
  const mocked = useMocked();
  useDocumentTitle(documentTitle ?? (typeof title === "string" ? title : []));
  return (
    <header className={cx("flex flex-col gap-4 sm:flex-row sm:items-start sm:justify-between sm:gap-6", className)}>
      <div className="min-w-0">
        {back && <div className="mb-2 flex">{back}</div>}
        <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
          <h1
            className={cx(
              "min-w-0 truncate text-2xl/8 font-semibold",
              mono ? "font-mono tracking-[-0.03em]" : "tracking-[-0.015em]",
            )}
          >
            {title}
          </h1>
          {status}
          {mocked && <MockedBadge />}
        </div>
        {facts && facts.length > 0 && <Facts items={facts} className="mt-1" />}
      </div>
      {actions && <div className={cx("flex shrink-0 items-center gap-2", back ? "sm:mt-7" : undefined)}>{actions}</div>}
    </header>
  );
}
