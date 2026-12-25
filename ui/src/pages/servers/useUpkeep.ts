import { useEffect, useState } from "react";
import { api, toApiError, type ApiError, type Job, type Upkeep } from "../../api";

const reportEveryMs = 5 * 60_000;
const outputEveryMs = 2000;

export type UpdatesRun = { job: Job; output: string };

export type UpkeepState = { report?: Upkeep; error?: ApiError; run?: UpdatesRun };

export function useUpkeep(organizationId: string, id: string, { shown, connected, session }: { shown: boolean; connected: boolean; session: string }) {
  const [report, setReport] = useState<Upkeep>();
  const [error, setError] = useState<ApiError>();
  const [run, setRun] = useState<UpdatesRun>();
  const [refusals, setRefusals] = useState(0);
  const jobId = run?.job.id;
  const running = run?.job.state === "running";

  useEffect(() => {
    if (!shown) return;
    let cancelled = false;
    api
      .latestUpdatesJob(organizationId, id)
      .then((job) => !cancelled && job && setRun((last) => (last?.job.id === job.id ? last : { job, output: "" })))
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [shown, session, refusals, organizationId, id]);

  useEffect(() => {
    if (!shown || !jobId) return;
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout>;
    let offset = 0;
    let output = "";
    const read = async () => {
      let more = true;
      try {
        const { output: next, nextOffset, ...job } = await api.job(organizationId, jobId, offset);
        if (cancelled) return;
        offset = nextOffset;
        output += next;
        more = job.state === "running";
        setRun({ job, output });
      } catch {
        if (cancelled) return;
      }
      if (more) timer = setTimeout(read, outputEveryMs);
    };
    read();
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [shown, jobId, organizationId]);

  useEffect(() => {
    if (!connected) {
      setReport(undefined);
      setError(undefined);
      return;
    }
    if (!shown) return;
    let cancelled = false;
    const read = () =>
      api
        .serverUpkeep(organizationId, id)
        .then((next) => {
          if (cancelled) return;
          setReport(next);
          setError(undefined);
        })
        .catch((err) => !cancelled && setError(toApiError(err)));
    read();
    const timer = setInterval(read, reportEveryMs);
    return () => {
      cancelled = true;
      clearInterval(timer);
      if (running) {
        setReport(undefined);
        setError(undefined);
      }
    };
  }, [shown, connected, running, session, organizationId, id]);

  return { state: { report, error, run }, started: (job: Job) => setRun({ job, output: "" }), refused: () => setRefusals((n) => n + 1) };
}
