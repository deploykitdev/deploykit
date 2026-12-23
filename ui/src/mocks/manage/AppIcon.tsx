import type { App } from "../data";
import { AppLogo } from "../../components/AppLogo";

export function AppIcon({ app, className }: { app: App; className?: string }) {
  return <AppLogo name={app.name} template={app.source.kind === "catalog" ? app.source.template : undefined} className={className} />;
}
