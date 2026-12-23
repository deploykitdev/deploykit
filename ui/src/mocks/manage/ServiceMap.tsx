import { useCallback, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { Link as RouterLink } from "react-router";
import { Card } from "../../components/Card";
import { cx } from "../../components/cx";
import { ErrorIcon, HealthyIcon, ServerIcon, SiteIcon, StorageIcon } from "../../components/icons";
import { Time } from "../../components/Time";
import { now, servers, type App, type Service } from "../data";
import { disk, diskGB, memory } from "./fixtures";

// Data is only the databases and caches. The services stand in one list,
// callers above the services they call, and the wires between them run down the
// list's left edge, a rail inside the section: they never leave it and never
// cross a row.

type Section = 0 | 1 | 2;
type Edge = { from: string; to: string };

type Model = {
  domains: { id: string; domain: string; service: Service }[];
  services: Service[];
  unrouted: Service[];
  data: Service[];
  section: Record<string, Section>;
  edges: Edge[];
  portOf: Record<string, number | undefined>;
  expanded: boolean;
};

const isData = (s: Service) => s.role === "database" || s.role === "cache";

function modelOf(app: App): Model {
  const data = app.services.filter(isData);
  const running = app.services.filter((s) => !isData(s));
  const callers = (name: string) => running.filter((s) => uses(s).includes(name));

  // A service's depth is one past its deepest caller, so callers stand above.
  const depth: Record<string, number> = {};
  const deep = (s: Service, seen = new Set<string>()): number => {
    if (depth[s.name] !== undefined) return depth[s.name];
    if (seen.has(s.name)) return 0;
    seen.add(s.name);
    const from = callers(s.name);
    return (depth[s.name] = s.domain || !from.length ? 0 : Math.max(...from.map((c) => deep(c, seen))) + 1);
  };
  running.forEach((s) => deep(s));

  const unrouted = running.filter((s) => !s.domain && !callers(s.name).length);
  const routed = running.filter((s) => !unrouted.includes(s));
  const pos: Record<string, number> = {};
  const levels = Math.max(0, ...routed.map((s) => depth[s.name])) + 1;
  const services: Service[] = [];
  for (let i = 0; i < levels; i++) {
    const level = routed.filter((s) => depth[s.name] === i);
    // Under their callers' average place, so the rail's runs stay short.
    const centre = (s: Service) => {
      const from = callers(s.name).filter((c) => pos[c.name] !== undefined);
      return from.length ? from.reduce((n, c) => n + pos[c.name], 0) / from.length : 0;
    };
    level.sort((a, b) => centre(a) - centre(b) || Number(isProblem(b)) - Number(isProblem(a)) || uses(b).length - uses(a).length);
    for (const s of level) pos[s.name] = services.push(s);
  }
  const allPos = (name: string) => pos[name] ?? services.length + 1 + unrouted.findIndex((s) => s.name === name);
  const dataCentre = (d: Service) => {
    const from = running.filter((s) => uses(s).includes(d.name));
    return from.length ? from.reduce((n, s) => n + allPos(s.name), 0) / from.length : Infinity;
  };
  // What keeps data first, the most first; then caches that keep nothing, so two-line cards stack above one-line ones.
  data.sort((a, b) => Number(!a.volumes?.length) - Number(!b.volumes?.length) || diskGB(b) - diskGB(a) || dataCentre(a) - dataCentre(b));

  const domains = services.filter((s) => s.domain).map((s) => ({ id: `domain:${s.domain}`, domain: s.domain!, service: s }));
  const section: Record<string, Section> = {};
  for (const d of domains) section[d.id] = 0;
  for (const s of running) section[s.name] = 1;
  for (const s of data) section[s.name] = 2;
  const edges: Edge[] = [
    ...domains.map((d) => ({ from: d.id, to: d.service.name })),
    ...app.services.flatMap((s) => uses(s).filter((to) => section[to] !== undefined).map((to) => ({ from: s.name, to }))),
  ];
  const portOf: Record<string, number | undefined> = {};
  for (const s of app.services) portOf[s.name] = s.port;
  return { domains, services, unrouted, data, section, edges, portOf, expanded: running.length <= EXPANDED_UP_TO };
}

const key = (e: Edge) => `${e.from}>${e.to}`;
const failing = (e: Edge) => e.from === "realtime" && e.to === "db";

type Box = { l: number; r: number; t: number; b: number };

export function ServiceMap({ app }: { app: App }) {
  const [model] = useState(() => modelOf(app));
  const { edges } = model;
  const canvas = useRef<HTMLDivElement>(null);
  const els = useRef(new Map<string, HTMLElement>());
  const [boxes, setBoxes] = useState<Record<string, Box>>({});
  const [hover, setHover] = useState<string | null>(null);
  const traced = hover ?? "";

  const register = useCallback(
    (name: string) => (el: HTMLElement | null) => {
      if (el) els.current.set(name, el);
      else els.current.delete(name);
    },
    [],
  );

  useLayoutEffect(() => {
    const root = canvas.current;
    if (!root) return;
    const measure = () => {
      const o = root.getBoundingClientRect();
      const next: Record<string, Box> = {};
      els.current.forEach((el, name) => {
        const r = el.getBoundingClientRect();
        next[name] = { l: r.left - o.left, r: r.right - o.left, t: r.top - o.top, b: r.bottom - o.top };
      });
      setBoxes(next);
    };
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(root);
    return () => ro.disconnect();
  }, []);

  const lit = edges.filter((e) => e.from === traced || e.to === traced);
  const rail = lit.some((e) => model.section[e.from] === 1 && model.section[e.to] === 1);
  const split = lit.some((e) => e.from === traced && model.section[e.from] === 1 && model.section[e.to] === 1) && lit.some((e) => e.to === traced && model.section[traced] === 1);
  const near = new Set([traced, ...lit.flatMap((e) => [e.from, e.to])]);
  // A wire's port sits on the service it reaches, in place of its memory while lit.
  const port = (name: string) => {
    // The hovered node keeps its memory, so a chip always marks what it reaches.
    if (name === traced && model.section[name] !== 2) return null;
    const into = lit.filter((e) => e.to === name);
    if (!into.length || model.portOf[name] === undefined) return null;
    return <Chip>:{model.portOf[name]}</Chip>;
  };
  const node = { register, traced, onHover: setHover, dimmed: (name: string) => hover !== null && !near.has(name) };
  const label = (id: string) => model.domains.find((d) => d.id === id)?.domain ?? id;
  const onScreen = (a: string, b: string) => model.section[a] - model.section[b] || (boxes[a]?.t ?? 0) - (boxes[b]?.t ?? 0);
  const hovered = app.services.find((x) => x.name === hover);
  const summary = hover
    ? describe({
        name: label(hover),
        state: hovered && isProblem(hovered) ? `${hovered.state}, ${hovered.restarts} restarts` : undefined,
        from: lit.filter((e) => e.to === hover).map((e) => e.from).sort(onScreen).map(label),
        to: lit.filter((e) => e.from === hover && !failing(e)).map((e) => e.to).sort(onScreen),
        broken: lit.filter((e) => e.from === hover && failing(e)).map((e) => e.to),
        domain: model.section[hover] === 0,
        isData: (n) => model.section[n] === 2,
        label,
      })
    : null;
  const running = app.services.filter((s) => !isProblem(s)).length;
  const problems = app.services.filter(isProblem).length;

  const head = (s: Service) => (
    <>
      <StateIcon service={s} className="size-3.5" />
      <span className="flex-1 truncate font-mono text-ui">{s.name}</span>
      {s.domain ? <SiteIcon aria-label="Has a domain" className="size-3.5 text-subtle" /> : null}
      {port(s.name) ?? <span className={cx("text-xs tabular-nums", isProblem(s) ? "text-error" : "text-muted")}>{isProblem(s) ? `${s.restarts} restarts` : memory(s.memoryMB)}</span>}
    </>
  );
  const row = (s: Service) =>
    model.expanded ? (
      // The expanded row keeps the compact row's first line, so wires meet it at the same height.
      <Node key={s.name} name={s.name} {...node} problem={isProblem(s)} className="px-2.5">
        <span className="flex h-[30px] items-center gap-2">{head(s)}</span>
        <span className="-mt-1 flex items-center gap-1 truncate pb-2 pl-5.5 text-xs text-subtle tabular-nums">
          <Image service={s} />
          <span aria-hidden>·</span>
          <span className="shrink-0">{Number(s.cpu.toFixed(1))}% CPU</span>
          <span aria-hidden>·</span>
          <span className="shrink-0">up {uptime(s.started)}</span>
        </span>
      </Node>
    ) : (
      <Node key={s.name} name={s.name} {...node} problem={isProblem(s)} className="flex h-8 items-center gap-2 px-2.5">
        {head(s)}
      </Node>
    );

  return (
    <Card className="mt-6 overflow-hidden">
      <div onMouseLeave={() => setHover(null)} className="relative overflow-x-auto bg-page bg-[radial-gradient(var(--line)_1px,transparent_1px)] bg-size-[16px_16px] px-6 pt-20 pb-6">
        <p className="absolute top-6 left-6 flex h-7 items-center gap-1.5 rounded-md border border-line bg-surface px-2.5 text-xs shadow-e1">
          <span className={cx("size-1.5 rounded-full", problems ? "bg-error" : "bg-success")} aria-hidden />
          {problems ? `${running} of ${app.services.length} running` : `All ${running} running`}
        </p>
        <p className="absolute top-6 left-1/2 flex h-7 max-w-[56%] -translate-x-1/2 items-center text-xs whitespace-nowrap text-muted">
          <span className="truncate">{summary ?? "Point at anything to trace its connections."}</span>
        </p>
        <p className="absolute top-6 right-6 flex h-7 items-center gap-1.5 rounded-md border border-line bg-surface px-2.5 text-xs text-muted shadow-e1">
          <ServerIcon aria-hidden className="size-3.5" />
          <span className="font-mono text-fg">{app.server}</span>
          {servers.find((x) => x.name === app.server)?.region}
        </p>

        <div ref={canvas} className="relative mx-auto flex w-max items-start gap-x-20">
          <svg aria-hidden className="pointer-events-none absolute inset-0 z-10 size-full overflow-visible">
            {/* The failing wire goes on top. */}
            {[...lit].sort((a, b) => Number(failing(a)) - Number(failing(b))).map((e) => (
              <Wire key={key(e)} edge={e} boxes={boxes} model={model} traced={traced} split={split} />
            ))}
          </svg>

          <Tray at={0} register={register} title="Internet" note={count(model.domains.length)} className="w-[264px]">
            {model.domains.map((d) => (
              <Node key={d.id} name={d.id} {...node} className="px-2.5 py-2">
                <span className="flex items-center gap-2">
                  <SiteIcon aria-hidden className="size-3.5 shrink-0 text-muted" />
                  <span className="truncate font-mono text-xs">{d.domain}</span>
                </span>
                <span className="mt-0.5 block pl-5.5 text-xs text-subtle">HTTPS</span>
              </Node>
            ))}
          </Tray>

          <div className="flex w-[332px] flex-col gap-3">
            {/* While a wire runs on the rail, the card grows left to make room for it; the rows stay where they are. */}
            <Tray at={1} register={register} title="Services" note={count(model.services.length, model.services.filter(isProblem).length)} className={cx("transition-[margin,padding] duration-100 ease-out", rail && "-ml-4 pl-5.5")}>
              <div ref={register("rows")} className="flex flex-col gap-1.5">
                {model.services.map(row)}
              </div>
            </Tray>
            {model.unrouted.length > 0 && (
              <Tray at={3} register={register} title="Background" note={count(model.unrouted.length, model.unrouted.filter(isProblem).length)}>
                <div className="flex flex-col gap-1.5">{model.unrouted.map(row)}</div>
              </Tray>
            )}
          </div>

          <Tray at={2} register={register} title="Data" note={count(model.data.length, model.data.filter(isProblem).length)} className="w-[264px]">
            {model.data.map((s) => (
              <Node key={s.name} name={s.name} {...node} problem={isProblem(s)} className="px-2.5">
                <span className="flex h-[30px] items-center gap-2">
                  <StateIcon service={s} className="size-3.5" />
                  <span className="flex-1 truncate font-mono text-ui">{s.name}</span>
                  {port(s.name) ?? <span className="text-xs text-muted tabular-nums">{memory(s.memoryMB)}</span>}
                </span>
                {s.volumes?.length ? (
                  <span className="-mt-1 flex items-center gap-1 pb-2 pl-5.5 text-xs text-subtle tabular-nums">
                    <StorageIcon aria-hidden className="size-3.5" />
                    {disk(diskGB(s))}
                    <span aria-hidden>·</span>
                    {s.volumes.some((v) => v.backup) ? (
                      <span>
                        backed up <Time date={s.volumes.find((v) => v.backup)!.backup!} now={now} />
                      </span>
                    ) : (
                      <span className="text-fg">not backed up</span>
                    )}
                  </span>
                ) : null}
              </Node>
            ))}
          </Tray>
        </div>

      </div>
    </Card>
  );
}

function describe(d: { name: string; state?: string; from: string[]; to: string[]; broken: string[]; domain: boolean; isData: (n: string) => boolean; label: (n: string) => string }) {
  const names = (list: string[]) =>
    list.map((n, i) => (
      <span key={n}>
        {i > 0 && ", "}
        <span className="font-mono text-fg">{n}</span>
      </span>
    ));
  // Past four, a list is counted instead: the wires already say which.
  const callees = (list: string[]) => {
    if (list.length <= 4) return names(list.map(d.label));
    const data = list.filter(d.isData).length;
    const services = list.length - data;
    return [services && `${services} services`, data && `${data} data stores`].filter(Boolean).join(" and ");
  };
  const parts: ReactNode[] = [];
  if (d.state) parts.push(<span key="s" className="text-error">{d.state}</span>);
  if (d.from.length) parts.push(<span key="f">called by {names(d.from)}</span>);
  if (d.to.length) parts.push(<span key="t">{d.domain ? "serves " : "calls "}{callees(d.to)}</span>);
  if (d.broken.length) parts.push(<span key="b" className="text-error">can't reach {d.broken.map(d.label).join(", ")}</span>);
  return (
    <>
      <span className="font-mono text-fg">{d.name}</span>
      {parts.length ? parts.map((p, i) => <span key={i}>{i === 0 ? " — " : " · "}{p}</span>) : " — talks to nothing in this app"}
    </>
  );
}

/** Apps with this many services or fewer, outside Data, get expanded rows. */
const EXPANDED_UP_TO = 6;

/**
 * Image names what a service runs: the image without its registry, then the
 * tag, which never truncates. When the image only repeats the service's own
 * name (immich-server runs immich-server), the tag is enough.
 */
function Image({ service: s }: { service: Service }) {
  const repo = s.image.split("/").pop()!;
  const repeats = s.name.endsWith(repo) || repo.endsWith(s.name);
  return (
    <span className="flex min-w-0 font-mono">
      {!repeats && <span className="truncate">{repo}</span>}
      <span className="shrink-0">{repeats ? s.tag : `:${s.tag}`}</span>
    </span>
  );
}

/** uptime says how long a service has run, in its largest whole unit. */
function uptime(started: Date) {
  const minutes = Math.max(0, Math.floor((now.getTime() - started.getTime()) / 60000));
  if (minutes < 60) return `${minutes} min`;
  const hours = Math.floor(minutes / 60);
  if (hours < 48) return `${hours} h`;
  return `${Math.floor(hours / 24)} days`;
}

const count = (n: number, bad = 0) => (
  <>
    {n}
    {bad > 0 && <span className="text-error"> · {bad} unhealthy</span>}
  </>
);

type Register = (name: string) => (el: HTMLElement | null) => void;
type NodeProps = { register: Register; traced: string; onHover: (name: string) => void; dimmed: (name: string) => boolean };

function Chip({ bad, children }: { bad?: boolean; children: ReactNode }) {
  return <span className={cx("rounded border bg-page px-1 font-mono text-[11px] leading-4", bad ? "border-error-line text-error" : "border-line text-muted")}>{children}</span>;
}

function Tray({ at, register, title, note, className, children }: { at: number; register: Register; title: string; note?: ReactNode; className?: string; children: ReactNode }) {
  return (
    <section ref={register(`tray:${at}`)} className={cx("relative rounded-xl border border-line bg-inset/60 p-1.5 dark:bg-inset/40", className)}>
      <header className="flex h-7 items-center gap-2 px-1.5">
        <h3 className="text-xs font-medium">{title}</h3>
        {note && <p className="truncate text-xs text-muted">{note}</p>}
      </header>
      <div className="flex flex-col gap-1.5">{children}</div>
    </section>
  );
}

function Node({ name, register, traced, onHover, dimmed, problem, className, children }: NodeProps & { name: string; problem?: boolean; className?: string; children: ReactNode }) {
  return (
    <RouterLink
      to="#"
      ref={register(name)}
      onMouseEnter={() => onHover(name)}
      onFocus={() => onHover(name)}
      className={cx(
        "focus-ring relative z-20 block rounded-lg border bg-surface text-left shadow-e1 transition-[opacity,background-color,border-color] duration-100 ease-out hover:bg-row-hover",
        problem ? "border-error" : traced === name ? "border-check" : "border-line",
        // An unhealthy row steps back less, so its state still shows without joining the trace.
        dimmed(name) && (problem ? "opacity-60" : "opacity-40"),
        className,
      )}
    >
      {children}
    </RouterLink>
  );
}

const mid = (b: Box) => (b.t + b.b) / 2;

/**
 * route draws a wire at right angles. Between sections it turns in the gap
 * between their trays. Between two services it leaves the caller's left edge,
 * runs down or up the rail and enters the callee's left edge. There is one
 * rail: every wire it carries shares the traced service, and the arrowhead
 * at a wire's end says which way it goes.
 */
function route(e: Edge, boxes: Record<string, Box>, m: Model, traced: string, split: boolean) {
  const a = boxes[e.from];
  const b = boxes[e.to];
  if (!a || !b) return null;
  const sa = m.section[e.from];
  const sb = m.section[e.to];
  // Every wire meets a box at its vertical centre, one line or two.
  let y1 = mid(a);
  let y2 = mid(b);
  // When the hovered service has wires both in and out on its left edge, in arrives at a quarter of its height and out leaves at three quarters, so the rail reads as two runs. Otherwise wires meet it level.
  if (split && e.from === traced && sb === 1 && sa === 1) y1 += 8;
  if (split && e.to === traced && sb === 1) y2 -= 8;
  if (sa === 1 && sb === 1) {
    const rows = boxes.rows;
    if (!rows) return null;
    const x = rows.l - 15;
    return { d: poly([[a.l, y1], [x, y1], [x, y2], [b.l, y2]]), start: { x: a.l, y: y1 }, end: { x: b.l, y: y2 } };
  }
  const ta = boxes[`tray:${sa}`];
  const tb = boxes[`tray:${sb}`];
  if (!ta || !tb) return null;
  const g = (ta.r + tb.l) / 2;
  // Nearly level runs straight across instead of jogging.
  if (Math.abs(y1 - y2) < 6) y1 = y2;
  return { d: poly([[a.r, y1], [g, y1], [g, y2], [b.l, y2]]), start: { x: a.r, y: y1 }, end: { x: b.l, y: y2 } };
}

function Wire({ edge, boxes, model, traced, split }: { edge: Edge; boxes: Record<string, Box>; model: Model; traced: string; split: boolean }) {
  const r = route(edge, boxes, model, traced, split);
  if (!r) return null;
  const bad = failing(edge);
  // Wires into the hovered node are quieter than the ones out of it: in and out read apart on the shared rail.
  const inbound = edge.to === traced;
  return (
    <>
      <path d={r.d} fill="none" strokeWidth={inbound && !bad ? 1 : 1.5} className={bad ? "stroke-error" : inbound ? "stroke-muted" : "stroke-fg"} strokeDasharray={bad ? "5 4" : undefined} />
      <circle cx={r.start.x} cy={r.start.y} r={2} className={bad ? "fill-error" : inbound ? "fill-muted" : "fill-fg"} />
      <path d={`M${r.end.x - 8},${r.end.y - 4.5} L${r.end.x},${r.end.y} L${r.end.x - 8},${r.end.y + 4.5} Z`} className={bad ? "fill-error" : inbound ? "fill-muted" : "fill-fg"} />
    </>
  );
}

const uses = (s: Service) => s.dependsOn ?? [];
const isProblem = (s: Service) => s.state !== "running";

function StateIcon({ service, className }: { service: Service; className?: string }) {
  return isProblem(service) ? (
    <ErrorIcon aria-label="Unhealthy" className={cx("size-4 shrink-0 text-error", className)} />
  ) : (
    <HealthyIcon aria-label="Running" className={cx("size-4 shrink-0 text-success", className)} />
  );
}

type Pt = [number, number];

function poly(pts: Pt[]) {
  const p = pts.filter((q, i) => i === 0 || q[0] !== pts[i - 1][0] || q[1] !== pts[i - 1][1]);
  let d = `M${p[0][0]},${p[0][1]}`;
  for (let i = 1; i < p.length - 1; i++) {
    const [px, py] = p[i - 1];
    const [cx, cy] = p[i];
    const [nx, ny] = p[i + 1];
    const l1 = Math.hypot(cx - px, cy - py);
    const l2 = Math.hypot(nx - cx, ny - cy);
    const r = Math.min(8, l1 / 2, l2 / 2);
    if (r < 0.5) {
      d += ` L${cx},${cy}`;
      continue;
    }
    d += ` L${cx - ((cx - px) / l1) * r},${cy - ((cy - py) / l1) * r} Q${cx},${cy} ${cx + ((nx - cx) / l2) * r},${cy + ((ny - cy) / l2) * r}`;
  }
  const last = p[p.length - 1];
  return `${d} L${last[0]},${last[1]}`;
}
