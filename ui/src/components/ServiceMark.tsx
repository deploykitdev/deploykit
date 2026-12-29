import { t } from "../lang";
import { cx } from "./cx";

export type Standing = "public" | "internal" | "database";

const standings: Standing[] = ["public", "internal", "database"];

const marks: Record<Standing, string> = {
  public: "bg-fg",
  internal: "bg-data-2",
  database: "border-[1.5px] border-muted",
};

export const byStanding = <T,>(services: T[], standing: (service: T) => Standing) =>
  [...services].sort((a, b) => standings.indexOf(standing(a)) - standings.indexOf(standing(b)));

export function ServiceMark({ kind, className }: { kind: Standing; className?: string }) {
  return <span aria-hidden className={cx("size-2 shrink-0 rounded-[2px]", marks[kind], className)} />;
}

export function ServiceMarks({ services }: { services: Standing[] }) {
  return (
    <span aria-hidden className="inline-flex shrink-0 items-center gap-0.5">
      {byStanding(services, (kind) => kind).map((kind, i) => (
        <ServiceMark key={i} kind={kind} />
      ))}
    </span>
  );
}

export function MarkLegend() {
  const labels: Record<Standing, string> = { public: t("Has a domain"), internal: t("Internal"), database: t("Database") };
  return (
    <span className="flex items-center gap-4 text-xs text-muted">
      {standings.map((kind) => (
        <span key={kind} className="flex items-center gap-1.5">
          <ServiceMark kind={kind} />
          {labels[kind]}
        </span>
      ))}
    </span>
  );
}
