import { lazy, StrictMode, Suspense } from "react";
import { createRoot } from "react-dom/client";
import { CSPProvider } from "@base-ui/react/csp-provider";
import { createBrowserRouter, RouterProvider, type RouteObject } from "react-router";
import "./index.css";
import { ToastProvider } from "./components/Toast";
import { TooltipProvider } from "./components/Tooltip";
import { DevBuildBanner } from "./DevBuildBanner";
import { devicePath } from "./pages/afterLogIn";
import { LogIn } from "./pages/LogIn";
import { ActivityIcon, TerminalIcon } from "./components/icons";
import { gitHubPaths } from "./mocks/github/paths";
import { mockPages, mockSettings, type MockPage } from "./mocks/paths";
import { loadWhenIdle, page } from "./page";
import { accountPath } from "./pages/account/sections";
import { NotFound } from "./pages/NotFound";
import { PageError } from "./pages/PageError";
import { settingsSections } from "./pages/settings/sections";
import { Placeholder } from "./pages/Placeholder";
import { Register } from "./pages/Register";

const Gallery = import.meta.env.DEV ? lazy(() => import("./design/Gallery")) : null;
const Screens = import.meta.env.DEV ? lazy(() => import("./design/Screens")) : null;

const mockRoutes: RouteObject[] = (Object.keys(mockPages) as MockPage[]).map((name) => {
  const lazy = page(() => import("./mocks"), (m) => <m.MockedPage name={name} />);
  return name === "overview" ? { index: true, lazy } : { path: mockPages[name].slice(1), lazy };
});

const mockSettingsRoutes: RouteObject[] = mockSettings.map((section) => ({
  path: settingsSections()[section].path.slice(1),
  lazy: page(() => import("./mocks"), (m) => <m.MockedSettings section={section} />),
}));

const routes: RouteObject[] = [
  {
    lazy: page(() => import("./pages/Shell"), (m) => <m.Shell />),
    children: [
      { path: "/", lazy: page(() => import("./pages/organization/OrganizationLayout"), (m) => <m.OrganizationHome />) },
      {
        lazy: page(() => import("./pages/account/AccountPage"), (m) => <m.AccountLayout />),
        children: [
          { path: accountPath("profile"), lazy: page(() => import("./pages/account/Profile"), (m) => <m.Profile />) },
          { path: accountPath("security"), lazy: page(() => import("./pages/account/Security"), (m) => <m.Security />) },
          { path: accountPath("sessions"), lazy: page(() => import("./pages/account/Sessions"), (m) => <m.Sessions />) },
          { path: accountPath("tokens"), lazy: page(() => import("./pages/account/Tokens"), (m) => <m.Tokens />) },
          { path: accountPath("appearance"), lazy: page(() => import("./pages/account/Appearance"), (m) => <m.Appearance />) },
        ],
      },
      {
        // Static paths such as /account rank above it, so an organization's ID never shadows them.
        path: "/:organization",
        lazy: page(() => import("./pages/organization/OrganizationLayout"), (m) => <m.OrganizationLayout />),
        children: [
          ...mockRoutes,
          { path: "catalog", lazy: page(() => import("./pages/catalog/Catalog"), (m) => <m.CatalogPage />) },
          { path: "catalog/:template", lazy: page(() => import("./pages/catalog/CatalogApp"), (m) => <m.CatalogAppPage />) },
          { path: "catalog/:template/install", lazy: page(() => import("./pages/catalog/Install"), (m) => <m.InstallPage />) },
          { path: "apps", lazy: page(() => import("./pages/apps/Apps"), (m) => <m.Apps />) },
          { path: "apps/:app", lazy: page(() => import("./pages/apps/AppPage"), (m) => <m.AppPage />) },
          { path: "servers", lazy: page(() => import("./pages/servers/Servers"), (m) => <m.Servers />) },
          { path: "servers/new", lazy: page(() => import("./pages/servers/NewServer"), (m) => <m.NewServer />) },
          { path: "servers/:server", lazy: page(() => import("./pages/servers/Server"), (m) => <m.ServerPage place="overview" />) },
          { path: "servers/:server/upkeep", lazy: page(() => import("./pages/servers/Server"), (m) => <m.ServerPage place="upkeep" />) },
          { path: "servers/:server/agent", lazy: page(() => import("./pages/servers/Server"), (m) => <m.ServerPage place="agent" />) },
          {
            path: "servers/:server/terminal",
            element: (
              <Placeholder title="Terminal" icon={TerminalIcon} empty="Not built yet">
                A shell on the server opens here.
              </Placeholder>
            ),
          },
          {
            path: "activity",
            element: (
              <Placeholder title="Activity" icon={ActivityIcon} empty="No activity yet">
                Deployments, installs and changes across the organization show up here.
              </Placeholder>
            ),
          },
          {
            path: "settings",
            lazy: page(() => import("./pages/settings/SettingsPage"), (m) => <m.SettingsLayout />),
            children: [
              { index: true, lazy: page(() => import("./pages/settings/General"), (m) => <m.General />) },
              { path: "members", lazy: page(() => import("./pages/settings/Members"), (m) => <m.Members />) },
              { path: "connections", lazy: page(() => import("./pages/settings/Connections"), (m) => <m.Connections />) },
              { path: gitHubPaths.hosts, lazy: page(() => import("./mocks"), (m) => <m.MockedGitHosts />) },
              { path: gitHubPaths.connection, lazy: page(() => import("./mocks"), (m) => <m.MockedGitHubConnection />) },
              { path: gitHubPaths.connect, lazy: page(() => import("./mocks"), (m) => <m.MockedConnectGitHub />) },
              ...mockSettingsRoutes,
            ],
          },
        ],
      },
    ],
  },
  ...(Gallery && Screens
    ? [
        {
          path: "/design/screen/:name",
          element: (
            <Suspense>
              <Screens />
            </Suspense>
          ),
        },
        {
          path: "/design/:section?",
          element: (
            <Suspense>
              <Gallery />
            </Suspense>
          ),
        },
      ]
    : []),
  { path: devicePath, lazy: page(() => import("./pages/Device"), (m) => <m.Device />) },
  { path: "/login", element: <LogIn /> },
  { path: "/register", element: <Register /> },
  { path: "*", element: <NotFound /> },
];

const router = createBrowserRouter([{ errorElement: <PageError />, hydrateFallbackElement: <></>, children: routes }]);

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    {/* The Content Security Policy forbids inline <style> elements, which
        some Base UI parts would otherwise add. */}
    <CSPProvider disableStyleElements>
      <TooltipProvider>
        <ToastProvider>
          <RouterProvider router={router} useTransitions={false} />
        </ToastProvider>
      </TooltipProvider>
    </CSPProvider>
    {import.meta.env.DEV && <DevBuildBanner />}
  </StrictMode>,
);

loadWhenIdle(routes);
