import type { ReactNode } from "react";
import { Card } from "../components/Card";
import { EmptyState } from "../components/EmptyState";
import type { Icon } from "../components/icons";
import { PageHeader } from "../components/PageHeader";

export function Placeholder({
  title,
  documentTitle,
  icon,
  empty,
  children,
}: {
  title: string;
  /** The browser tab's name, when it needs more than the title. */
  documentTitle?: string[];
  icon: Icon;
  empty: string;
  children: ReactNode;
}) {
  return (
    <>
      <PageHeader title={title} documentTitle={documentTitle} />
      <Card className="mt-6">
        <EmptyState icon={icon} title={empty}>
          {children}
        </EmptyState>
      </Card>
    </>
  );
}
