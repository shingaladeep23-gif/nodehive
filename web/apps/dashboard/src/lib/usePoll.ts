import { useCallback, useEffect, useRef, useState } from "react";

/** Fetch-and-poll: runs `fn` immediately, then re-runs every `intervalMs`
 *  (0 = no polling). Matches the server-rendered dashboard's cadence
 *  (5s transitional / 60s running / 0 terminal). */
export function usePoll<T>(fn: () => Promise<T>, intervalMs: number, deps: unknown[] = []) {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<Error | null>(null);
  const fnRef = useRef(fn);
  fnRef.current = fn;

  const load = useCallback(async () => {
    try {
      setData(await fnRef.current());
      setError(null);
    } catch (e) {
      setError(e as Error);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    if (!intervalMs) return;
    const t = setInterval(() => void load(), intervalMs);
    return () => clearInterval(t);
  }, [intervalMs, load]);

  return { data, error, reload: load };
}
