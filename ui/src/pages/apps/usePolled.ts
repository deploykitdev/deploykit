import { useEffect, useState } from "react";
import { useNavigate } from "react-router";
import { ApiError, toApiError } from "../../api";

export type Polled<T> = { value?: T; error: ApiError | null; retry: () => void };

export function usePolled<T>(key: string | null, load: () => Promise<T>, nextIn: (value: T) => number): Polled<T> {
  const navigate = useNavigate();
  const [value, setValue] = useState<T>();
  const [error, setError] = useState<ApiError | null>(null);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    setValue(undefined);
    setError(null);
    if (key === null) return;
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let last: { value: T } | undefined;
    async function poll() {
      try {
        const loaded = await load();
        if (cancelled) return;
        last = { value: loaded };
        setValue(loaded);
      } catch (err) {
        if (cancelled) return;
        if (err instanceof ApiError && err.status === 401) {
          navigate("/login", { replace: true });
          return;
        }
        if (!last) {
          setError(toApiError(err));
          return;
        }
      }
      timer = setTimeout(poll, nextIn(last.value));
    }
    poll();
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [key, attempt, navigate]);

  return { value, error, retry: () => setAttempt((n) => n + 1) };
}
