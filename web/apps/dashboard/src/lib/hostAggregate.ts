import { useCallback, useEffect, useState } from "react";
import { api, type HostEarnings, type HostRow } from "./api";

export interface WeekRow {
  period_start: string;
  period_end: string;
  gpu_seconds: number;
  gross_usd: number;
  host_share_usd: number;
}

export interface HostAggregate {
  hosts: HostRow[];
  /** Per-host earnings, keyed by host id. Missing while a fetch is in flight. */
  byHost: Record<string, HostEarnings>;
  totalShareUsd: number;
  /** The revenue share the server reports. Read from the payload rather than
   *  hardcoded, so a future renegotiation shows up here without a code change. */
  hostSharePct: number | null;
  /** Fleet-wide weeks, newest first. */
  weeks: WeekRow[];
  online: number;
  unreachable: number;
  activeRentals: number;
}

/**
 * The /v1 contract exposes earnings one host at a time, but a hosting front
 * door has to answer "what did my machines make" across the whole fleet. This
 * fans out over the host list and folds the weeks together by period.
 */
export function useHostAggregate(intervalMs = 60000) {
  const [data, setData] = useState<HostAggregate | null>(null);
  const [error, setError] = useState<Error | null>(null);

  const load = useCallback(async () => {
    try {
      const hosts = await api.get<HostRow[]>("/v1/hosts");
      const settled = await Promise.all(
        hosts.map((h) =>
          api
            .get<HostEarnings>(`/v1/hosts/${h.id}/earnings`)
            .then((e) => [h.id, e] as const)
            // One unreadable host must not blank the whole page; it just
            // contributes nothing to the totals.
            .catch(() => null),
        ),
      );

      const byHost: Record<string, HostEarnings> = {};
      for (const row of settled) if (row) byHost[row[0]] = row[1];

      const merged = new Map<string, WeekRow>();
      let totalShareUsd = 0;
      let hostSharePct: number | null = null;
      for (const e of Object.values(byHost)) {
        totalShareUsd += e.total_share_usd;
        if (hostSharePct === null) hostSharePct = e.host_share_pct;
        for (const w of e.weeks) {
          const cur = merged.get(w.period_start);
          if (cur) {
            cur.gpu_seconds += w.gpu_seconds;
            cur.gross_usd += w.gross_usd;
            cur.host_share_usd += w.host_share_usd;
          } else {
            merged.set(w.period_start, { ...w });
          }
        }
      }

      setData({
        hosts,
        byHost,
        totalShareUsd,
        hostSharePct,
        weeks: [...merged.values()].sort((a, b) => b.period_start.localeCompare(a.period_start)),
        online: hosts.filter((h) => h.status === "ONLINE").length,
        unreachable: hosts.filter(
          (h) => (h.status === "ONLINE" || h.status === "DRAINING") && !h.host_reachable,
        ).length,
        activeRentals: hosts.reduce((a, h) => a + h.active_instances, 0),
      });
      setError(null);
    } catch (e) {
      setError(e as Error);
    }
  }, []);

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
