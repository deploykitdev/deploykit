import { useEffect, useRef, useState } from "react";
import { api, toApiError, type ApiError, type AppLogLine } from "../../api";
import { addLines, readFrom } from "./logs";

const pollMs = 2000;

export type AppLogsState = { lines?: AppLogLine[]; error?: ApiError };

export function useAppLogs(organizationId: string, id: string, { connected, running }: { connected: boolean; running: boolean }): AppLogsState {
  const [state, setState] = useState<AppLogsState>({});
  const kept = useRef<AppLogLine[] | undefined>(undefined);

  useEffect(() => {
    if (!connected) return;
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout>;
    const read = async () => {
      if (!document.hidden) {
        try {
          const { lines } = await api.appLogs(organizationId, id, readFrom(kept.current ?? []));
          if (cancelled) return;
          kept.current = addLines(kept.current ?? [], lines);
          setState({ lines: kept.current });
          if (!running) return;
        } catch (err) {
          if (cancelled) return;
          setState({ lines: kept.current, error: toApiError(err) });
        }
      }
      timer = setTimeout(read, pollMs);
    };
    read();
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [organizationId, id, connected, running]);

  return state;
}
