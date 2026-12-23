import { useId, type ReactNode } from "react";
import { cx } from "./cx";

export function FormSection({ title, description, className, children }: { title: ReactNode; description?: ReactNode; className?: string; children: ReactNode }) {
  const id = useId();
  return (
    <section
      aria-labelledby={id}
      className={cx("grid gap-x-6 gap-y-4 border-line px-4 py-6 sm:px-5 [&+&]:border-t sm:grid-cols-[240px_minmax(0,1fr)]", className)}
    >
      <div>
        <h3 id={id} className="text-sm font-semibold">
          {title}
        </h3>
        {description && <p className="mt-1 text-ui text-muted">{description}</p>}
      </div>
      <div className="flex min-w-0 flex-col gap-4">{children}</div>
    </section>
  );
}
