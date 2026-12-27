import { lazy, Suspense, useEffect, useLayoutEffect, useState, type ReactNode } from "react";
import { screenOrganization } from "../mocks/data";
import { useParams, useSearchParams } from "react-router";
import { ApiError, type AccessToken, type DeviceLogin, type Session, type User } from "../api";
import { Appearance } from "../pages/account/Appearance";
import { checkAvatar } from "../pages/account/checks";
import type { Crop } from "../pages/account/crop";
import { ProfileView } from "../pages/account/Profile";
import { accountPath } from "../pages/account/sections";
import { SecurityView } from "../pages/account/Security";
import { SessionsView } from "../pages/account/Sessions";
import { TokensView } from "../pages/account/Tokens";
import { ConfirmDialog } from "../pages/Confirm";
import { DeviceView } from "../pages/Device";
import { LogInView } from "../pages/LogIn";
import { RegisterView } from "../pages/Register";
import { ShellView } from "../pages/Shell";
import { portrait, scene } from "./portrait";
import { appListScreens } from "./appListScreens";
import { appScreens } from "./appScreens";
import { catalogScreens } from "./catalogScreens";
import { serverScreens } from "./serverScreens";

const user: User = { id: "usr_01m9v8b92xe71atb8rm422yxhq", name: "Marta Reis", email: "marta@northwind.dev", avatarUrl: "", createdAt: "", updatedAt: "" };
const pictured: User = { ...user, avatarUrl: portrait() };
const profile = (page: ReactNode, who = user) => (
  <ShellView organization={screenOrganization} user={who} current={accountPath("profile")}>
    {page}
  </ShellView>
);
const security = (page: ReactNode) => (
  <ShellView organization={screenOrganization} user={user} current={accountPath("security")}>
    {page}
  </ShellView>
);
// The crop dialog over her Profile page, on a photo drawn from a data: URL
// as a chosen file would be from its bytes.
const landscape = { url: scene(1500, 1000, 1150), width: 1500, height: 1000 };
const upright = { url: scene(900, 1600, 560), width: 900, height: 1600 };
function Cropping({
  photo = landscape,
  initial,
  uploading,
  error,
}: {
  photo?: { url: string; width: number; height: number };
  initial?: Crop;
  uploading?: boolean;
  error?: ApiError;
}) {
  const [source, setSource] = useState<HTMLImageElement | null>(null);
  useEffect(() => {
    const img = new Image();
    img.src = photo.url;
    img.decode().then(() => setSource(img));
  }, [photo.url]);
  const crop = source ? { picture: { source, width: photo.width, height: photo.height }, initial } : undefined;
  return profile(<ProfileView user={pictured} picture={{ uploading, error, crop }} />, pictured);
}
const sessions = (page: ReactNode) => (
  <ShellView organization={screenOrganization} user={user} current={accountPath("sessions")}>
    {page}
  </ShellView>
);
const appearance = (page: ReactNode) => (
  <ShellView organization={screenOrganization} user={user} current={accountPath("appearance")}>
    {page}
  </ShellView>
);

// Her devices, from the documentation ranges and read as the server sees
// them (IPv6 by its /64), started and last used this many minutes ago.
const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();
const device = (id: string, client: string, userAgent: string, started: number, active: number): Session => ({
  id: `sess_${id}`,
  userId: user.id,
  client,
  userAgent,
  createdAt: ago(started),
  activeAt: ago(active),
  expiresAt: ago(active - 30 * 1440),
});
const thisDevice = device(
  "01m9v8b92xe71atb8rm422yxhq",
  "192.0.2.41",
  "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36",
  14 * 1440 + 200,
  0,
);
const phone = device(
  "01ma2k7d4fq0c9vn3hx8sy6t1b",
  "2001:db8:4f2a:1c00::/64",
  "Mozilla/5.0 (iPhone; CPU iPhone OS 18_6 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.1 Mobile/15E148 Safari/604.1",
  3 * 1440 + 90,
  320,
);
const laptop = device(
  "01m7z3c8r5wq2e6y9tb4hn0vxk",
  "198.51.100.7",
  "Mozilla/5.0 (X11; Ubuntu; Linux x86_64; rv:146.0) Gecko/20100101 Firefox/146.0",
  41 * 1440 + 30,
  9 * 1440 + 60,
);
const devices = [thisDevice, phone, laptop];

const tokens = (page: ReactNode) => (
  <ShellView organization={screenOrganization} user={user} current={accountPath("tokens")}>
    {page}
  </ShellView>
);
// Made and last used this many days ago, and expiring this many days ahead.
const accessToken = (id: string, name: string, hint: string, created: number, used?: number, expires?: number): AccessToken => ({
  id: `tok_${id}`,
  userId: user.id,
  name,
  hint,
  createdAt: ago(created * 1440),
  usedAt: used === undefined ? undefined : ago(used * 1440),
  expiresAt: expires === undefined ? undefined : ago(-expires * 1440),
});
const deployToken = accessToken("01m9v8b92xe71atb8rm422yxhq", "GitHub Actions deploy", "Q7ZA", 62, 0.01, 120);
const accessTokens = [
  deployToken,
  accessToken("01ma2k7d4fq0c9vn3hx8sy6t1b", "Backup check script", "C2RE", 30, 1.2),
  accessToken("01m7z3c8r5wq2e6y9tb4hn0vxk", "Laptop CLI", "N4BD", 200, 3, 6),
  accessToken("01m6d3f8g1h4j7k0l2z5x9c6vb", "Staging smoke tests", "E6DK", 120, 35, -30),
];
const wrongPassword = new ApiError(400, "Check the fields below.", {
  code: "invalid",
  fields: { password: [{ code: "invalid", message: "This isn't your current password." }] },
});

const deviceLogin: DeviceLogin = {
  id: "devlogin_01m9v8b92xe71atb8rm422yxhq",
  name: "deployctl on martas-macbook",
  client: "203.0.113.24",
  createdAt: new Date().toISOString(),
  expiresAt: new Date().toISOString(),
};

// Whole pages in a given state, at /design/screen/<name> in development, for
// screenshots and the design canvas. `values` fills the form as if typed.
const screens: Record<string, { page: ReactNode; values?: Record<string, string> }> = {
  ...serverScreens(user),
  ...catalogScreens(user),
  ...appListScreens(user),
  ...appScreens(user),
  login: { page: <LogInView /> },
  "login-signup-open": { page: <LogInView signupOpen /> },
  "login-missing": {
    page: <LogInView errors={{ email: "Enter your email address.", password: "Enter your password." }} />,
  },
  "login-invalid": {
    page: <LogInView error={new ApiError(401, "Invalid email address or password.")} />,
    // The page clears the password after wrong credentials.
    values: { email: "marta@northwind.dev" },
  },
  "login-limited": {
    page: <LogInView error={new ApiError(429, "Too many attempts. Try again in 42 seconds.")} />,
    values: { email: "marta@northwind.dev", password: "correct-horse" },
  },
  "login-pending": { page: <LogInView pending />, values: { email: "marta@northwind.dev", password: "correct-horse-battery" } },
  "first-account": { page: <RegisterView state={{ open: true, firstUser: true }} /> },
  register: { page: <RegisterView state={{ open: true, firstUser: false }} /> },
  "register-errors": {
    page: <RegisterView state={{ open: true, firstUser: false }} errors={{ password: "At least 12 characters." }} />,
    values: { name: "Inês Duarte", email: "ines@northwind.dev", password: "short" },
  },
  "register-taken": {
    page: <RegisterView state={{ open: true, firstUser: false }} error={new ApiError(409, "This email address already has an account.", {
      code: "conflict",
      fields: { email: [{ code: "taken", message: "This email address already has an account." }] },
    })} />,
    values: { name: "Inês Duarte", email: "ines@northwind.dev", password: "a-long-enough-passphrase" },
  },
  "register-closed": { page: <RegisterView state={{ open: false, firstUser: false }} /> },
  device: { page: <DeviceView step={{ kind: "code" }} /> },
  "device-wrong-code": {
    page: <DeviceView step={{ kind: "code" }} error={new ApiError(404, "That code isn't right, has expired or was already used.", { code: "not_found" })} />,
    values: { code: "WDJB-MJHT" },
  },
  "device-approve": { page: <DeviceView step={{ kind: "decide", code: "WDJB-MJHT", login: deviceLogin }} email={user.email} /> },
  "device-approve-refused": {
    page: (
      <DeviceView
        step={{ kind: "decide", code: "WDJB-MJHT", login: deviceLogin }}
        email={user.email}
        error={new ApiError(409, "You have as many tokens as you can. Delete one first.", { code: "conflict" })}
      />
    ),
  },
  "device-approved": { page: <DeviceView step={{ kind: "approved" }} /> },
  "device-refused": { page: <DeviceView step={{ kind: "refused" }} /> },
  profile: { page: profile(<ProfileView user={user} />) },
  "profile-errors": {
    page: profile(<ProfileView user={user} name={{ errors: { name: "Enter your name." } }} email={{ errors: { email: "Enter your email address." } }} />),
    values: { name: "", email: "" },
  },
  "profile-taken": {
    page: profile(
      <ProfileView
        user={user}
        email={{
          error: new ApiError(409, "This email address already has an account.", {
            code: "conflict",
            fields: { email: [{ code: "taken", message: "This email address already has an account." }] },
          }),
        }}
      />,
    ),
    values: { email: "ines@northwind.dev" },
  },
  "profile-pending": {
    page: profile(<ProfileView user={user} email={{ pending: true }} />),
    values: { email: "marta.reis@northwind.dev" },
  },
  "profile-picture": { page: profile(<ProfileView user={pictured} />, pictured) },
  "profile-picture-none": { page: profile(<ProfileView user={user} />) },
  "profile-picture-uploading": { page: profile(<ProfileView user={pictured} picture={{ uploading: true }} />, pictured) },
  "profile-picture-refused": {
    page: profile(
      <ProfileView
        user={user}
        picture={{
          error: new ApiError(400, "Check the fields below.", {
            code: "invalid",
            fields: { avatar: [{ code: "invalid", message: "Use a JPEG, PNG or WebP picture." }] },
          }),
        }}
      />,
    ),
  },
  "profile-picture-too-large": {
    page: profile(<ProfileView user={pictured} picture={{ errors: checkAvatar({ type: "image/jpeg", size: 9 * 2 ** 20 }) }} />, pictured),
  },
  "profile-picture-crop": { page: <Cropping /> },
  "profile-picture-crop-moved": { page: <Cropping initial={{ x: 1150, y: 700, zoom: 2 }} /> },
  "profile-picture-crop-uploading": { page: <Cropping initial={{ x: 1150, y: 700, zoom: 2 }} uploading /> },
  "profile-picture-crop-refused": {
    page: <Cropping initial={{ x: 1150, y: 700, zoom: 2 }} error={new ApiError(0, "Can't reach deploykit. Check your connection and try again.")} />,
  },
  // A phone's upright photo, for a 320px-wide window.
  "profile-picture-crop-narrow": { page: <Cropping photo={upright} /> },
  security: { page: security(<SecurityView user={user} />) },
  "security-errors": {
    page: security(<SecurityView user={user} password={{ errors: { password: "At least 12 characters." } }} />),
    values: { password: "short" },
  },
  "security-confirm": {
    page: security(
      <>
        <SecurityView user={user} password={{ pending: true }} />
        <ConfirmDialog open email={user.email} />
      </>,
    ),
    values: { password: "a-long-enough-passphrase" },
  },
  "security-confirm-errors": {
    page: security(
      <>
        <SecurityView user={user} password={{ pending: true }} />
        <ConfirmDialog open email={user.email} errors={{ password: "Enter your current password." }} />
      </>,
    ),
  },
  "security-confirm-wrong-password": {
    page: security(
      <>
        <SecurityView user={user} password={{ pending: true }} />
        <ConfirmDialog open email={user.email} password="correct-horse" error={wrongPassword} />
      </>,
    ),
  },
  "security-confirm-limited": {
    page: security(
      <>
        <SecurityView user={user} password={{ pending: true }} />
        <ConfirmDialog open email={user.email} password="correct-horse" error={new ApiError(429, "Too many attempts. Try again in 42 seconds.", { code: "too_many_requests" })} />
      </>,
    ),
  },
  appearance: { page: appearance(<Appearance />) },
  sessions: { page: sessions(<SessionsView sessions={devices} current={thisDevice.id} />) },
  "sessions-alone": { page: sessions(<SessionsView sessions={[thisDevice]} current={thisDevice.id} />) },
  "sessions-loading": { page: sessions(<SessionsView current={thisDevice.id} />) },
  "sessions-failed": {
    page: sessions(<SessionsView current={thisDevice.id} loadError={new ApiError(0, "Can't reach deploykit. Check your connection and try again.")} />),
  },
  "sessions-logging-out": { page: sessions(<SessionsView sessions={devices} current={thisDevice.id} loggingOut={new Set([phone.id])} />) },
  "sessions-log-out-failed": {
    page: sessions(
      <SessionsView
        sessions={devices}
        current={thisDevice.id}
        failure={{ title: "Couldn't log out Firefox on Ubuntu", error: new ApiError(500, "Something went wrong on our side. Try again.", { code: "internal" }) }}
      />,
    ),
  },
  tokens: { page: tokens(<TokensView tokens={accessTokens} />) },
  "tokens-none": { page: tokens(<TokensView tokens={[]} />) },
  "tokens-loading": { page: tokens(<TokensView />) },
  "tokens-failed": {
    page: tokens(<TokensView loadError={new ApiError(0, "Can't reach deploykit. Check your connection and try again.")} />),
  },
  "tokens-create": { page: tokens(<TokensView tokens={accessTokens} editing={{ kind: "create" }} />) },
  "tokens-create-no-expiry": {
    page: tokens(<TokensView tokens={accessTokens} editing={{ kind: "create" }} createValues={{ name: "Backup check script", expiry: "never" }} />),
  },
  "tokens-create-errors": {
    page: tokens(
      <TokensView tokens={accessTokens} editing={{ kind: "create" }} createValues={{ errors: { name: "Enter a name." } }} />,
    ),
  },
  "tokens-create-confirm": {
    page: tokens(
      <>
        <TokensView tokens={accessTokens} editing={{ kind: "create" }} createValues={{ name: "GitHub Actions deploy" }} busy />
        <ConfirmDialog open email={user.email} />
      </>,
    ),
  },
  "tokens-create-full": {
    page: tokens(
      <TokensView
        tokens={accessTokens}
        editing={{ kind: "create" }}
        createValues={{ name: "GitHub Actions deploy" }}
        editError={new ApiError(409, "You have as many tokens as you can. Delete one first.", { code: "conflict" })}
      />,
    ),
  },
  "tokens-created": {
    page: tokens(
      <TokensView tokens={accessTokens} editing={{ kind: "created", result: { token: deployToken, secret: "dkp_5JQ2W7XMBR4TNVK3HC6YDPQ7ZA" } }} />,
    ),
  },
  "tokens-delete": { page: tokens(<TokensView tokens={accessTokens} editing={{ kind: "delete", token: accessTokens[2] }} />) },
  "tokens-delete-failed": {
    page: tokens(
      <TokensView
        tokens={accessTokens}
        failure={{ title: "Couldn't delete Laptop CLI", error: new ApiError(500, "Something went wrong on our side. Try again.", { code: "internal" }) }}
      />,
    ),
  },
  // Sessions from before devices were kept, a client that isn't a browser
  // and the longest names, which must not break their rows.
  "sessions-unknown": {
    page: sessions(
      <SessionsView
        sessions={[
          thisDevice,
          device("01m8q6w2e9r4t7y1u3i5o8p0as", "2001:db8:ffff:ffff::/64", "curl/8.7.1", 2 * 1440, 1500),
          device(
            "01m6d3f8g1h4j7k0l2z5x9c6vb",
            "2001:db8:85a3:8d3::/64",
            "Mozilla/5.0 (Linux; Android 14; SAMSUNG SM-S918B) AppleWebKit/537.36 (KHTML, like Gecko) SamsungBrowser/26.0 Chrome/122.0.0.0 Mobile Safari/537.36",
            20 * 1440,
            6 * 1440,
          ),
          device("01m1n4b7v0c3x6z9a2s5d8f1gh", "", "", 60 * 1440, 25 * 1440),
        ]}
        current={thisDevice.id}
      />,
    ),
  },
};

// The apps exploration loads on its own, so a page there that fails to load
// can't take the auth screens down with it.
const AppScreen = lazy(() =>
  import("../mocks").then(({ appScreens }) => ({
    default: function AppScreen({ name }: { name: string }) {
      const page = appScreens()[name]?.page;
      useLayoutEffect(() => {
        document.body.setAttribute("data-height", String(pageHeight()));
      });
      return page ?? <p className="p-8 text-ui text-muted">No app screen called {name}. Try one of: {Object.keys(appScreens()).join(", ")}.</p>;
    },
  })),
);

/**
 * pageHeight is the window height that shows the whole page. Under the shell
 * the page scrolls inside its panel, so add what the panel hides.
 */
function pageHeight() {
  const panel = document.querySelector<HTMLElement>("[data-page-panel]");
  const hidden = panel ? panel.scrollHeight - panel.clientHeight : 0;
  return document.documentElement.scrollHeight + hidden;
}

export default function Screens() {
  const { name = "" } = useParams();
  const [params] = useSearchParams();
  const theme = params.get("theme");
  const keepFocus = params.get("focus") === "1";
  const screen = screens[name];
  // Set before the page first paints, so no colour transition is caught
  // halfway in a screenshot.
  if (theme === "dark" || theme === "light") {
    document.documentElement.classList.toggle("dark", theme === "dark");
  }

  useLayoutEffect(() => {
    for (const [field, value] of Object.entries(screen?.values ?? {})) {
      const input = document.querySelector<HTMLInputElement>(`input[name="${field}"]`);
      if (input) input.value = value;
    }
    // A static picture of a page shows no focus ring, unless ?focus=1 asks
    // for the page as it loads, its first field focused.
    if (!keepFocus && document.activeElement instanceof HTMLElement) document.activeElement.blur();
    document.body.setAttribute("data-height", String(pageHeight()));
  }, [screen, theme, keepFocus]);

  if (!screen && /^(apps?|service|settings|account)-|^(overview(-[\w-]+)?|servers)$/.test(name)) {
    return (
      <Suspense>
        <AppScreen name={name} />
      </Suspense>
    );
  }
  if (!screen) {
    return <p className="p-8 text-ui text-muted">No screen called {name}. Try one of: {Object.keys(screens).join(", ")}.</p>;
  }
  return <>{screen.page}</>;
}
