-- 0012_availability.sql — Phase 4 host availability windows (HOST-3 / Δ5).
-- A host owner controls when their machine serves (e.g. a gamer hosts only
-- overnight). NULL = always available (curated hosts + the pre-feature default,
-- byte-identical placement). A weekly recurring schedule in UTC:
--   {"windows":[{"dow":1,"start":"20:00","end":"23:59"}, ...]}
-- dow = 0..6 (Sun..Sat). An explicit empty {"windows":[]} = paused (never
-- placed on). Outside a window the host gets no NEW placements; running
-- instances ride the existing resume path if the host then powers off.
ALTER TABLE hosts ADD COLUMN availability jsonb;
