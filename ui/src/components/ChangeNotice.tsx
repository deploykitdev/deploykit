import type { ReactNode } from "react";
import { InfoIcon } from "./icons";

export function ChangeNotice({ action, children }: { action?: ReactNode; children: ReactNode }) {
  return (
    <div className="flex min-h-9 items-center gap-1.5 border-b border-line bg-page px-4 py-2 text-ui sm:px-5">
      <InfoIcon aria-hidden className="size-4 shrink-0 text-muted" />
      <p role="status" className="min-w-0 flex-1 text-fg">
        {children}
      </p>
      {action && <div className="shrink-0">{action}</div>}
    </div>
  );
}
