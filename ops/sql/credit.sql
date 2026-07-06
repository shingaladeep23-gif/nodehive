-- R-25 founder credit query (ships in the ops runbook; NO API, NO automation —
-- "credited on your weekly statement", never "automatically"). Computes credit
-- minutes per account = per-host UNREACHABLE windows ∩ instance lifetimes.
--
-- Source of truth is the append-only `events` table (§6, billing seam):
--   host.offline  — sweeper ONLINE->OFFLINE at 60s silence (sweeper.go stepOfflineFlip)
--   host.online   — agent heartbeat recovery (agentapi)
--   instance.running   — billing START (store.go)
--   instance.deleting / .destroyed / .failed — billing STOP
--
-- KNOWN GAPS the founder must account for (documented, not silently wrong):
--  1. WG-only failures (tunnel down, heartbeats fine, R-17) do NOT yet emit a
--     host event — they need the alerter (WS-5/T12b) to emit `host.tunnel_down`/
--     `host.tunnel_up`; until then those windows are invisible here. Add them to
--     the host-window UNION once the alerter ships.
--  2. DRAINING-host unreachable windows aren't bracketed (status doesn't change,
--     R-32). Acceptable: DRAINING carries only non-billed admin-pinned instances.
--  3. A window spanning a week boundary is bucketed by its OVERLAP START; split
--     by hand if a window crosses Sun/Mon and that matters for a statement.
--
-- Usage: psql "$NH_DSN" -v week="'2026-06-08'" -f credit.sql   (ISO week start)

WITH host_windows AS (
    -- pair each host.offline with the next recovery for that host (open -> now())
    SELECT entity_id AS host_id,
           occurred_at AS down_at,
           LEAD(occurred_at) OVER (PARTITION BY entity_id ORDER BY occurred_at) AS next_at,
           event_type
    FROM events
    WHERE entity_type = 'host' AND event_type IN ('host.offline','host.online')
),
unreachable AS (
    SELECT host_id, down_at, COALESCE(next_at, now()) AS up_at
    FROM host_windows
    WHERE event_type = 'host.offline'
),
lifetimes AS (
    SELECT i.id AS instance_id, i.account_id, i.host_id::text AS host_id,
           r.started_at, COALESCE(term.ended_at, now()) AS ended_at
    FROM instances i
    JOIN LATERAL (
        SELECT min(occurred_at) AS started_at FROM events
        WHERE entity_type='instance' AND entity_id=i.id::text AND event_type='instance.running'
    ) r ON r.started_at IS NOT NULL
    LEFT JOIN LATERAL (
        SELECT min(occurred_at) AS ended_at FROM events
        WHERE entity_type='instance' AND entity_id=i.id::text
          AND event_type IN ('instance.deleting','instance.destroyed','instance.failed')
    ) term ON true
)
SELECT l.account_id,
       a.email,
       date_trunc('week', GREATEST(u.down_at, l.started_at))           AS week,
       l.instance_id,
       round(SUM(EXTRACT(EPOCH FROM
            (LEAST(u.up_at, l.ended_at) - GREATEST(u.down_at, l.started_at))) / 60.0)::numeric, 2)
                                                                       AS credit_minutes
FROM unreachable u
JOIN lifetimes l ON l.host_id = u.host_id
JOIN accounts  a ON a.id = l.account_id
WHERE LEAST(u.up_at, l.ended_at) > GREATEST(u.down_at, l.started_at)   -- real overlap only
GROUP BY l.account_id, a.email, week, l.instance_id
ORDER BY week, a.email;
