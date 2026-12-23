import { t } from "../lang";
import { cx } from "./cx";

export type Standing = "public" | "internal" | "database";

export const standings: Standing[] = ["public", "internal", "database"];

const marks: Record<Standing, string> = {
  public: "bg-fg",
  internal: "bg-data-2",
  database: "border-[1.5px] border-muted",
};

export function ServiceMark({ kind, className }: { kind: Standing; className?: string }) {
  return <span aria-hidden className={cx("size-2 shrink-0 rounded-[2px]", marks[kind], className)} />;
}

export function ServiceMarks({ services, className }: { services: Standing[]; className?: string }) {
  const ordered = [...services].sort((a, b) => standings.indexOf(a) - standings.indexOf(b));
  return (
    <span aria-hidden className={cx("inline-flex shrink-0 items-center gap-0.5", className)}>
      {ordered.map((kind, i) => (
        <ServiceMark key={i} kind={kind} />
      ))}
    </span>
  );
}

export function MarkLegend({ className }: { className?: string }) {
  const labels: Record<Standing, string> = { public: t("Has a domain"), internal: t("Internal"), database: t("Database") };
  return (
    <span className={cx("flex items-center gap-4 text-xs text-muted", className)}>
      {standings.map((kind) => (
        <span key={kind} className="flex items-center gap-1.5">
          <ServiceMark kind={kind} />
          {labels[kind]}
        </span>
      ))}
    </span>
  );
}
