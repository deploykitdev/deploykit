import { createContext, useContext, type ReactNode } from "react";
import { Badge } from "./Badge";
import { Tooltip } from "./Tooltip";

const MockedContext = createContext(false);

export function Mocked({ children }: { children: ReactNode }) {
  return <MockedContext.Provider value={true}>{children}</MockedContext.Provider>;
}

export function useMocked() {
  return useContext(MockedContext);
}

export function MockedBadge() {
  return (
    <Tooltip content="Made-up data. This isn't built yet.">
      <span tabIndex={0} className="focus-ring inline-flex rounded">
        <Badge tone="warning">Mocked</Badge>
      </span>
    </Tooltip>
  );
}
