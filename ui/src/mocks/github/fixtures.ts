import { at, daysAgo } from "../data";

export type Repository = { name: string; private: boolean; branch: string; pushed: Date; apps: string[] };

export type GitHubProblem = "uninstalled" | "suspended" | "unreachable" | "permissions";

export type GitHubPending = "repositories" | "approval";

export type GitHubConnection = {
  account: string;
  appName: string;
  by: string;
  added: Date;
  repositories: Repository[];
};

export const northwind: GitHubConnection = {
  account: "northwind-dev",
  appName: "deploykit-northwind-dev",
  by: "Marta Reis",
  added: daysAgo(96, 11, 20),
  repositories: [
    { name: "storefront", private: true, branch: "main", pushed: at(12, 58), apps: ["storefront"] },
    { name: "docs", private: false, branch: "main", pushed: daysAgo(1, 17, 20), apps: ["docs"] },
    { name: "invoices", private: true, branch: "main", pushed: daysAgo(6, 9, 15), apps: ["invoices", "invoices-staging"] },
    { name: "design-tokens", private: false, branch: "next", pushed: daysAgo(14), apps: [] },
  ],
};

export const appsOf = (c: GitHubConnection) => c.repositories.flatMap((r) => r.apps);
