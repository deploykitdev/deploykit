import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { cx } from "./cx";
import { PausedIcon } from "./icons";
import { LinkButton } from "./Link";
import { t } from "../lang";

// Seconds between attempts: 1, 2, 5 and 10, then every 30.
const schedule = [1, 2, 5, 10];
const steady = 30;

/**
 * It returns the seconds until the next attempt, how long updates have been
 * down (past 60, show the warning Alert instead of the strip) and retryNow.
 * Everything resets when down turns false.
 */
export function useRetry(down: boolean, retry: () => void) {
  const [attempt, setAttempt] = useState(0);
  const [retryIn, setRetryIn] = useState(schedule[0]);
  const [downFor, setDownFor] = useState(0);
  const retryRef = useRef(retry);
  useEffect(() => {
    retryRef.current = retry;
  });

  useEffect(() => {
    setAttempt(0);
    setRetryIn(schedule[0]);
    setDownFor(0);
    if (!down) return;
    const timer = setInterval(() => setDownFor((s) => s + 1), 1000);
    return () => clearInterval(timer);
  }, [down]);

  useEffect(() => {
    if (!down) return;
    if (retryIn > 0) {
      const timer = setTimeout(() => setRetryIn((s) => s - 1), 1000);
      return () => clearTimeout(timer);
    }
    retryRef.current();
    const next = attempt + 1;
    setAttempt(next);
    setRetryIn(schedule[next] ?? steady);
  }, [down, retryIn, attempt]);

  const retryNow = useCallback(() => {
    retryRef.current();
    const next = attempt + 1;
    setAttempt(next);
    setRetryIn(schedule[next] ?? steady);
  }, [attempt]);

  return { retryIn, downFor, retryNow };
}

export function ConnectionStrip({
  asOf,
  retryIn,
  onRetry,
  className,
  children,
}: {
  asOf: string;
  /** Seconds until the next automatic attempt; 0 while one is under way. */
  retryIn: number;
  onRetry: () => void;
  className?: string;
  /** Replaces the default "Paused at {asOf}" wording. */
  children?: ReactNode;
}) {
  return (
    <div className={cx("flex h-9 items-center gap-1.5 border-b border-line bg-page px-5 text-ui text-muted", className)}>
      <PausedIcon className="size-4 shrink-0" aria-hidden />
      <p className="min-w-0 flex-1 truncate">
        {/* Only the stable sentence is live, so the countdown isn't re-read every second. */}
        <span role="status">{children ?? t("Paused at {time}", { time: asOf })}</span>
        <span aria-hidden> · {retryIn > 0 ? t("retrying in {n}s", { n: retryIn }) : t("retrying…")}</span>
      </p>
      <LinkButton onClick={onRetry} className="shrink-0">
        {t("Retry now")}
      </LinkButton>
    </div>
  );
}
