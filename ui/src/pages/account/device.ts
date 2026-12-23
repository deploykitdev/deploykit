import { t } from "../../lang/index.ts";

// A handful of ordered checks, not a parser: it only has to tell a person which
// of their devices a session is.

// Most specific first: Edge, Opera and Samsung Internet also say Chrome,
// and every browser built on WebKit or Blink also says Safari. Chrome,
// Firefox and Edge on iOS name themselves CriOS, FxiOS and EdgiOS.
const browsers: [RegExp, string][] = [
  [/\bEdg(?:A|iOS)?\//, "Edge"],
  [/\bOPR\//, "Opera"],
  [/\bSamsungBrowser\//, "Samsung Internet"],
  [/\b(?:Firefox|FxiOS)\//, "Firefox"],
  [/\b(?:Chrome|CriOS)\//, "Chrome"],
  [/\bSafari\//, "Safari"],
];

// iOS says "like Mac OS X", and Android and ChromeOS run on Linux, so they
// come before macOS and Linux. Firefox on Ubuntu and Fedora names the
// distribution. An iPad asking for desktop sites says Macintosh, so it
// reads as macOS.
const systems: [RegExp, string][] = [
  [/\biPhone\b/, "iPhone"],
  [/\biPad\b/, "iPad"],
  [/\bAndroid\b/, "Android"],
  [/\bCrOS\b/, "ChromeOS"],
  [/\bWindows\b/, "Windows"],
  [/\bMacintosh\b/, "macOS"],
  [/\bUbuntu\b/, "Ubuntu"],
  [/\bFedora\b/, "Fedora"],
  [/\bLinux\b/, "Linux"],
];

/**
 * deviceName names the device behind a User-Agent: "Chrome on macOS", or
 * as much as it can tell ("Chrome", "iPhone"). A client that isn't a
 * browser, such as curl/8.7.1, gives its own name; an empty or unreadable
 * one, "Unknown device".
 */
export function deviceName(userAgent: string): string {
  const ua = userAgent.trim();
  // Every browser opens with Mozilla/; a command-line client with its own name.
  if (ua && !ua.startsWith("Mozilla/")) return ua.split(/[\s/]/)[0];
  const browser = browsers.find(([re]) => re.test(ua))?.[1];
  const system = systems.find(([re]) => re.test(ua))?.[1];
  if (browser && system) return t("{browser} on {system}", { browser, system });
  return browser ?? system ?? t("Unknown device");
}
