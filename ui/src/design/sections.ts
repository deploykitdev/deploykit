import { lazy, type ComponentType, type LazyExoticComponent } from "react";

// Each file default-exports its page.
export const sections: { slug: string; title: string; page: LazyExoticComponent<ComponentType> }[] = [
  { slug: "foundations", title: "Foundations", page: lazy(() => import("./FoundationsPage")) },
  { slug: "buttons", title: "Buttons and links", page: lazy(() => import("./ButtonsPage")) },
  { slug: "forms", title: "Forms", page: lazy(() => import("./FormsPage")) },
  { slug: "data", title: "Data display", page: lazy(() => import("./DataPage")) },
  { slug: "feedback", title: "Feedback", page: lazy(() => import("./FeedbackPage")) },
  { slug: "navigation", title: "Navigation", page: lazy(() => import("./NavigationPage")) },
  { slug: "overlays", title: "Overlays", page: lazy(() => import("./OverlaysPage")) },
  { slug: "patterns", title: "Patterns", page: lazy(() => import("./PatternsPage")) },
  { slug: "runs", title: "Runs and logs", page: lazy(() => import("./RunsPage")) },
];
