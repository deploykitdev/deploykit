import { at, daysAgo } from "../data";

export type HostedApp = {
  slug: string;
  name: string;
  template?: string;
  domain: string;
  version: string;
  change: string;
  by: string;
  deployed: Date;
  cpu: number;
  memoryMB: number;
  limitMB: number;
};

export const hostedApps: HostedApp[] = [
  { slug: "storefront", name: "storefront", domain: "shop.northwind.dev", version: "8f2c1ab", change: "Add gift card redemption", by: "Marta Reis", deployed: at(12, 58), cpu: 9.1, memoryMB: 637, limitMB: 1024 },
  { slug: "analytics", name: "Plausible", template: "plausible", domain: "analytics.northwind.dev", version: "2.1.4", change: "From the catalog", by: "Marta Reis", deployed: daysAgo(6, 9, 12), cpu: 4.8, memoryMB: 2348, limitMB: 3584 },
  { slug: "api", name: "api", domain: "api.northwind.dev", version: "c41e09d", change: "Rate limit exports", by: "Tomás Vale", deployed: at(11, 42), cpu: 4.2, memoryMB: 742, limitMB: 1024 },
  { slug: "docs", name: "docs", domain: "docs.northwind.dev", version: "2b7d5f0", change: "Document webhooks", by: "Inês Duarte", deployed: at(9, 12), cpu: 0.6, memoryMB: 58, limitMB: 128 },
  { slug: "status", name: "Uptime Kuma", template: "uptime-kuma", domain: "status.northwind.dev", version: "1.23.16", change: "From the catalog", by: "Marta Reis", deployed: daysAgo(19, 14, 2), cpu: 0.4, memoryMB: 138, limitMB: 256 },
];

export const READING_EVERY_MS = 2000;
export const READINGS = 60;

const noise = (seed: number) => {
  const x = Math.sin(seed * 12.9898) * 43758.5453;
  return x - Math.floor(x) - 0.5;
};

const SPIKE_EVERY = 23;
const spike = (reading: number, seed: number) => {
  const since = (reading + seed * 7) % SPIKE_EVERY;
  return since < 1 ? 0.21 : 0.3 * Math.exp(-since / 2.2);
};

const vary = (reading: number, seed: number) => Math.sin(reading / 7 + seed) * 0.08 + noise(reading + seed * 100) * 0.12 + spike(reading, seed) - 0.05;

export const cpuOf = (app: HostedApp, reading: number) => app.cpu * (1 + vary(reading, hostedApps.indexOf(app) + 1));
