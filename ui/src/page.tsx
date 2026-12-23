import type { ReactNode } from "react";
import type { RouteObject } from "react-router";

export function page<Module>(load: () => Promise<Module>, render: (module: Module) => ReactNode) {
  return async () => ({ element: render(await load()) });
}

export function loadWhenIdle(routes: RouteObject[]) {
  const whenIdle = window.requestIdleCallback ?? ((run: () => void) => setTimeout(run, 1000));
  whenIdle(() => {
    for (const route of routes) {
      if (typeof route.lazy === "function") route.lazy().catch(() => {});
      if (route.children) loadWhenIdle(route.children);
    }
  });
}
