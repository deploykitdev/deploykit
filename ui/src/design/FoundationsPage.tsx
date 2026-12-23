import * as icons from "../components/icons";
import { Section, Specimen } from "./Specimen";

const colours = [
  ["Surfaces", ["frame", "page", "surface", "inset", "hover", "hover-active", "row-hover"]],
  ["Floating layers", ["float", "float-hover", "float-footer"]],
  ["Lines", ["line", "control", "check", "float-line", "float-control"]],
  ["Text", ["fg", "muted", "subtle", "muted-float"]],
  ["Actions and accent", ["primary", "primary-hover", "primary-active", "on-primary", "destructive", "destructive-hover", "destructive-active", "on-destructive", "accent", "focus"]],
  ["Status", ["success", "warning", "error", "success-tint", "success-line", "success-fg", "warning-tint", "warning-line", "warning-fg", "error-tint", "error-line", "error-fg"]],
  ["Data", ["data", "data-2", "data-quiet", "threshold"]],
] as const;

const roles: [string, string, string][] = [
  ["Page title", "text-2xl/8 font-semibold tracking-[-0.015em]", "Servers"],
  ["Page title, identifier", "font-mono text-2xl/8 font-semibold tracking-[-0.03em]", "fra-web-1"],
  ["Dialog title, live commit", "text-base font-semibold", "Reboot fra-web-1?"],
  ["Section title", "text-sm font-semibold", "Recent deployments"],
  ["Row title", "text-sm font-medium", "Add gift card redemption to checkout"],
  ["Page subtitle, facts, tabs", "text-sm text-muted", "4 servers and 6 sites."],
  ["Body and controls", "text-ui", "The previous deployment stays live until this one passes its health check."],
  ["Meta, table headers", "text-xs text-muted", "storefront #218 · a41c9e2 · Marta Reis"],
  ["Metric", "text-2xl/7 font-semibold tabular-nums tracking-[-0.015em]", "82%"],
  ["Mono", "font-mono text-ui", "ssh deploy@203.0.113.42"],
  ["Log line", "font-mono text-xs leading-5", "12:58:51  built in 15.2s"],
];

export default function FoundationsPage() {
  const iconList = Object.entries(icons).filter(([name]) => name.endsWith("Icon")) as [string, icons.Icon][];
  return (
    <>
      {colours.map(([group, names]) => (
        <Section key={group} title={group}>
          {names.map((n) => (
            <Specimen key={n} name={`--${n}`}>
              <div className="h-12 w-28 rounded-md border border-line" style={{ background: `var(--${n})` }} />
            </Specimen>
          ))}
        </Section>
      ))}
      <Section title="Type" description="The only sizes. A new one needs a new role in brand/README.md first.">
        <div className="w-full divide-y divide-line">
          {roles.map(([role, cls, sample]) => (
            <div key={role} className="grid grid-cols-[220px_1fr] items-baseline gap-4 py-3">
              <span className="text-xs text-muted">{role}</span>
              <span className={cls}>{sample}</span>
            </div>
          ))}
        </div>
      </Section>
      <Section title="Elevation" description="By where an element sits, never by importance.">
        {(["e1", "e2", "e3"] as const).map((e) => (
          <Specimen key={e} name={`shadow-${e}`}>
            <div className={`h-20 w-40 rounded-lg border ${e === "e1" ? "border-line bg-surface shadow-e1" : e === "e2" ? "border-float-line bg-float shadow-e2" : "border-float-line bg-float shadow-e3"}`} />
          </Specimen>
        ))}
      </Section>
      <Section title="Icons" description="One glyph per meaning, from components/icons.ts.">
        <div className="grid w-full grid-cols-6 gap-3">
          {iconList.map(([name, Icon]) => (
            <div key={name} className="flex flex-col items-center gap-2 rounded-md border border-line bg-surface py-3">
              <Icon className="size-5 text-muted" aria-hidden />
              <span className="text-xs text-muted">{name.replace(/Icon$/, "")}</span>
            </div>
          ))}
        </div>
      </Section>
    </>
  );
}
