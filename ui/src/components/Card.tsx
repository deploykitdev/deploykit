import type { ComponentProps, ReactNode } from "react";
import { cx } from "./cx";

export function Card({ className, ...props }: ComponentProps<"section">) {
  return <section className={cx("rounded-lg border border-line bg-surface shadow-e1 max-sm:-mx-4 max-sm:rounded-none max-sm:border-x-0", className)} {...props} />;
}

export function CardHeader({ title, children, className }: { title: ReactNode; children?: ReactNode; className?: string }) {
  return (
    <div className={cx("flex h-12 items-center gap-2 border-b border-line px-4 sm:px-5", className)}>
      <h2 className="flex-1 truncate text-sm font-semibold">{title}</h2>
      {children && <div className="flex shrink-0 items-center gap-2 text-ui text-muted">{children}</div>}
    </div>
  );
}

export function CardBody({ className, ...props }: ComponentProps<"div">) {
  return <div className={cx("p-5", className)} {...props} />;
}

export function CardFooter({ note, children, className }: { note?: ReactNode; children?: ReactNode; className?: string }) {
  return (
    <div className={cx("flex items-center justify-end gap-2 rounded-b-[7px] max-sm:rounded-none border-t border-line bg-page px-4 py-3 sm:px-5", className)}>
      {note && <p className="mr-auto text-ui text-muted">{note}</p>}
      {children}
    </div>
  );
}
