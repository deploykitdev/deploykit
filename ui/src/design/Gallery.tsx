import { Suspense, useEffect, useLayoutEffect, useRef } from "react";
import { NavLink, useParams, useSearchParams } from "react-router";
import { cx } from "../components/cx";
import { sections } from "./sections";

/**
 * ?theme=light or ?theme=dark forces a theme, for screenshots; the body's data
 * attributes then say how tall the page is and where each section sits.
 */
export default function Gallery() {
  const { section = "foundations" } = useParams();
  const [params] = useSearchParams();
  const theme = params.get("theme");
  const page = sections.find((s) => s.slug === section);
  const ref = useRef<HTMLDivElement>(null);

  useLayoutEffect(() => {
    if (theme === "dark" || theme === "light") {
      document.documentElement.classList.toggle("dark", theme === "dark");
    }
  }, [theme]);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const measure = () => {
      document.body.setAttribute("data-height", String(Math.ceil(document.documentElement.scrollHeight)));
      const spans = [...document.querySelectorAll("[data-gallery-section]")].map((s) => {
        const r = s.getBoundingClientRect();
        return [s.querySelector("h2")?.textContent ?? "", Math.floor(r.top + scrollY), Math.ceil(r.bottom + scrollY)];
      });
      document.body.setAttribute("data-sections", JSON.stringify(spans));
    };
    // Polled, since headless Chrome runs no resize observers under a
    // virtual time budget.
    measure();
    const timer = setInterval(measure, 250);
    return () => clearInterval(timer);
  }, []);

  return (
    <div ref={ref} className="mx-auto w-[1248px] px-0 pt-8 pb-16">
      <header className="flex items-center gap-6 border-b border-line pb-4">
        <h1 className="text-2xl/8 font-semibold tracking-[-0.015em]">Components</h1>
        <nav className="flex flex-wrap gap-4 text-sm">
          {sections.map((s) => (
            <NavLink
              key={s.slug}
              to={`/design/${s.slug}${theme ? `?theme=${theme}` : ""}`}
              className={({ isActive }) => cx(isActive || (s.slug === "foundations" && !section) ? "font-medium text-fg" : "text-muted hover:text-fg")}
            >
              {s.title}
            </NavLink>
          ))}
        </nav>
      </header>
      <Suspense>{page ? <page.page /> : <p className="py-10 text-ui text-muted">No section called {section}.</p>}</Suspense>
    </div>
  );
}
