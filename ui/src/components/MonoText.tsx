import type { ReactNode } from "react";

const privateUseOpen = "\uE000";
const privateUseClose = "\uE001";

export function mono(value: string): string {
  return privateUseOpen + value + privateUseClose;
}

export function MonoText({ children }: { children: string }) {
  const parts: ReactNode[] = [];
  let rest = children;
  for (let i = 0; ; i++) {
    const start = rest.indexOf(privateUseOpen);
    const end = start < 0 ? -1 : rest.indexOf(privateUseClose, start);
    if (end < 0) {
      parts.push(rest);
      break;
    }
    parts.push(rest.slice(0, start));
    parts.push(
      <span key={i} className="font-mono">
        {rest.slice(start + 1, end)}
      </span>,
    );
    rest = rest.slice(end + 1);
  }
  return <>{parts}</>;
}
