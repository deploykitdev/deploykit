import type { ReactNode } from "react";
import { cx } from "../components/cx";

export function Section({ title, description, children }: { title: string; description?: string; children: ReactNode }) {
  return (
    <section data-gallery-section className="grid grid-cols-[240px_1fr] gap-8 border-t border-line py-10 first:border-t-0">
      <div>
        <h2 className="text-sm font-semibold">{title}</h2>
        {description && <p className="mt-1.5 text-ui text-muted">{description}</p>}
      </div>
      <div className="flex flex-wrap items-start gap-x-8 gap-y-6">{children}</div>
    </section>
  );
}

export function Specimen({ name, caption, wide, children }: { name: string; caption?: string; wide?: boolean; children: ReactNode }) {
  return (
    <figure className={cx("flex flex-col gap-3", wide && "w-full")}>
      <div className="flex min-h-8 flex-wrap items-center gap-2">{children}</div>
      <figcaption>
        <p className="text-xs font-medium">{name}</p>
        {caption && <p className="max-w-80 text-xs text-muted">{caption}</p>}
      </figcaption>
    </figure>
  );
}
