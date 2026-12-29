import type { ReactNode } from "react";
import type { StatusKind } from "../../components/StatusLabel";
import { Mono } from "../manage/shell";
import type { GitHubProblem } from "./fixtures";

type ProblemCopy = { status: StatusKind; word: string; title: string; body: ReactNode; fix?: string };

export const problems: Record<GitHubProblem, ProblemCopy> = {
  uninstalled: {
    status: "error",
    word: "Uninstalled",
    title: "The app was uninstalled on GitHub",
    body: "Your apps keep running, but deploykit can't read their code, so nothing new deploys.",
    fix: "Install again",
  },
  suspended: {
    status: "error",
    word: "Suspended",
    title: "The app is suspended on GitHub",
    body: "Your apps keep running, but nothing new deploys until an owner of the account lifts the suspension.",
    fix: "Open on GitHub",
  },
  unreachable: {
    status: "warning",
    word: "Pushes don't arrive",
    title: "GitHub can't reach this deploykit",
    body: (
      <>
        <Mono>deploykit.home.arpa</Mono> only works inside your network, so pushes don't deploy until deploykit has a public address. You can
        still deploy by hand.
      </>
    ),
  },
  permissions: {
    status: "warning",
    word: "Needs a permission",
    title: "deploykit needs one more permission",
    body: "Deployments go on, but don't show on their commits. In the app's settings on GitHub, set Deployments to read and write, then approve the change.",
    fix: "Open app settings",
  },
};
