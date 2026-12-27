import { useEffect, useState } from "react";
import { api, ApiError, toApiError, type App, type AppSettings, type AppStep, type Deployment, type Server, type Template } from "../../api";
import { isSettled } from "./status";

const unsettledPollMs = 1500;
const settledPollMs = 10_000;

export type LoadedApp = { app: App; server: Server; deployments: Deployment[] };

type Leaving = { onLoggedOut: () => void; onRemoved: (app: App) => void };

export function useApp(organizationId: string, id: string, { onLoggedOut, onRemoved }: Leaving) {
  const [loaded, setLoaded] = useState<LoadedApp>();
  const [notFound, setNotFound] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);
  const [round, setRound] = useState(0);

  useEffect(() => {
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout>;
    let last = loaded;
    const read = async () => {
      try {
        const app = await api.app(organizationId, id);
        const known = last?.deployments ?? [];
        const ended = known[0]?.id === app.deploymentId && known[0].status !== "in_progress";
        const [server, deployments] = await Promise.all([
          api.server(organizationId, app.serverId).catch((err) => {
            if (last?.server) return last.server;
            throw err;
          }),
          ended ? known : api.deployments(organizationId, id).catch(() => known),
        ]);
        if (cancelled) return;
        last = { app, server, deployments };
        setLoaded(last);
        setError(null);
      } catch (err) {
        if (cancelled) return;
        if (err instanceof ApiError && err.status === 401) return onLoggedOut();
        if (err instanceof ApiError && (err.status === 404 || err.status === 400)) {
          if (last?.app.want === "removed") onRemoved(last.app);
          else setNotFound(true);
          return;
        }
        if (!last) return setError(toApiError(err));
      }
      timer = setTimeout(read, last && isSettled(last.app) ? settledPollMs : unsettledPollMs);
    };
    read();
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [organizationId, id, round]);

  return {
    loaded,
    notFound,
    error,
    readAgain: () => {
      setError(null);
      setRound((n) => n + 1);
    },
    changed: (app: App) => {
      setLoaded((last) => last && { ...last, app });
      setRound((n) => n + 1);
    },
  };
}

function useAnswer<T>(key: string | undefined, read: () => Promise<T>): T | undefined {
  const [answer, setAnswer] = useState<T>();
  useEffect(() => {
    if (!key) return;
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout>;
    const ask = () =>
      read().then(
        (found) => {
          if (!cancelled) setAnswer(found);
        },
        () => {
          if (!cancelled) timer = setTimeout(ask, settledPollMs);
        },
      );
    ask();
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [key]);
  return answer;
}

export function useTemplate(slug = ""): Template | "gone" | undefined {
  return useAnswer<Template | "gone">(slug, () =>
    api.template(slug).catch((err) => {
      if (err instanceof ApiError && err.status === 404) return "gone";
      throw err;
    }),
  );
}

export function useFirstSteps(organizationId: string, app: App | undefined): AppStep[] | undefined {
  return useAnswer(app && `${app.id}/${app.deploymentId}`, () => api.appFirstSteps(organizationId, app?.id ?? ""));
}

export function useAppSettings(organizationId: string, app: App | undefined): AppSettings | undefined {
  return useAnswer(app && `${app.id}/${app.deploymentId}`, () => api.appSettings(organizationId, app?.id ?? ""));
}
