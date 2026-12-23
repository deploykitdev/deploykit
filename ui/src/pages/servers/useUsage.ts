import { useEffect, useRef, useState } from "react";
import { api, toApiError, type ApiError, type ServerMetrics } from "../../api";
import { useRetry } from "../../components/ConnectionStrip";
import { DAY_MS, WEEK_MS, withNewer } from "./usage";

const liveEveryMs = 2000;

export const STRIP_SECONDS = 60;

export type UsagePeriod = "live" | "day" | "week";

export type Usage = {
  readings?: ServerMetrics[];
  period: UsagePeriod;
  updating: boolean;
  week?: ServerMetrics[];
  clockOffsetSeconds?: number;
  error?: ApiError;
  retry?: { retryIn: number; downFor: number; retryNow: () => void };
};

type Live = { readings?: ServerMetrics[]; clockOffsetSeconds?: number; error?: ApiError };

export function useUsage(organizationId: string, id: string, { shown, connected }: { shown: boolean; connected: boolean }): Usage {
  const [live, setLive] = useState<Live>({});
  const [day, setDay] = useState<ServerMetrics[]>();
  const [week, setWeek] = useState<ServerMetrics[]>();
  const [historyError, setHistoryError] = useState<ApiError>();

  const readNow = useRef(() => {});
  useEffect(() => {
    if (!shown || !connected) return;
    let latest = 0;
    let readings: ServerMetrics[] = [];
    let timer: ReturnType<typeof setTimeout>;
    const read = async () => {
      clearTimeout(timer);
      const turn = ++latest;
      try {
        const { metrics, clockOffsetSeconds } = await api.liveServerMetrics(organizationId, id, readings.at(-1)?.time);
        if (turn !== latest) return;
        readings = withNewer(readings, metrics);
        setLive((last) => ({ readings: readings.length > 0 ? readings : last.readings, clockOffsetSeconds }));
        timer = setTimeout(read, liveEveryMs);
      } catch (err) {
        if (turn === latest) setLive((last) => ({ ...last, error: toApiError(err) }));
      }
    };
    readNow.current = read;
    read();
    return () => {
      latest = -1;
      clearTimeout(timer);
      setLive((last) => ({ ...last, error: undefined }));
    };
  }, [shown, connected, organizationId, id]);
  const down = shown && connected && live.error !== undefined;
  const retry = useRetry(down, () => readNow.current());

  useEffect(() => {
    if (!shown) return;
    let cancelled = false;
    api
      .serverMetricsSince(organizationId, id, new Date(Date.now() - WEEK_MS))
      .then(({ metrics }) => !cancelled && setWeek(metrics))
      .catch((err) => !cancelled && setHistoryError(toApiError(err)));
    return () => {
      cancelled = true;
    };
  }, [shown, organizationId, id]);

  const stopped = shown && !connected && !live.readings?.length;
  useEffect(() => {
    if (!stopped) return;
    let cancelled = false;
    api
      .serverMetricsSince(organizationId, id, new Date(Date.now() - DAY_MS))
      .then(({ metrics }) => !cancelled && setDay(metrics))
      .catch((err) => !cancelled && setHistoryError(toApiError(err)));
    return () => {
      cancelled = true;
    };
  }, [stopped, organizationId, id]);

  if (connected || live.readings?.length) {
    return { ...live, period: "live", updating: connected && !live.error, week, retry: down ? retry : undefined };
  }
  const stored = { updating: false, week, error: historyError };
  if (day?.length) return { ...stored, readings: day, period: "day" };
  return { ...stored, readings: day && week, period: "week" };
}
