-- 0017_attestation_enforcement.sql — AUDIT-1 finding 4, founder ruling
-- 2026-08-26 (option B: close the allowlist).
--
-- Until now approved_agents was skipped entirely while empty ("bootstrap mode:
-- any sha passes"), so attested_ok was decided by three booleans the host
-- asserted about itself. The allowlist now FAILS CLOSED: an unknown build is
-- rejected, not waved through.

-- Why the verdict was refused, so an operator is never told just "attestation
-- failed". NULL = never attested (matches attested_ok's existing convention).
ALTER TABLE hosts
    ADD COLUMN attestation_reason text;

-- Provenance for each approved build, so the founder can tell a deliberate
-- approval apart from the cutover grandfather below, and audit the latter.
ALTER TABLE approved_agents
    ADD COLUMN note        text,
    ADD COLUMN approved_by uuid REFERENCES accounts(id);

COMMENT ON TABLE approved_agents IS
    'Fleet-approved agent builds. FAIL CLOSED: a build absent from this table is '
    'refused attestation (an empty table now means nothing is approved, NOT that '
    'everything passes). Add builds via POST /v1/admin/approved-agents.';

-- THE CUTOVER SEED — the reason this migration is safe to deploy.
--
-- Flipping to fail-closed against an empty table would mark every attesting
-- host attested_ok=false at its next heartbeat. The alerter treats that as a
-- failed-attestation edge and QUARANTINES the host, sets payout_hold, and docks
-- reputation — and by deliberate design (R-41) that clears only by manual
-- founder SQL, per host. Deploying without this seed would therefore stop
-- placements AND withhold real money from every honest host in the fleet, with
-- a hand-run recovery for each one.
--
-- So we grandfather exactly the builds already running at the moment of the
-- switch: trust-on-first-use at cutover, fail-closed for every build after it.
-- Rows are marked so they can be audited and revoked.
--
-- CAVEAT, STATED PLAINLY: if a tampered agent is ALREADY in the fleet, its hash
-- is grandfathered here too. This seed closes the door for all future builds;
-- it does not retroactively verify the ones already inside. Review the seeded
-- rows (GET /v1/admin/approved-agents shows them) and DELETE any you do not
-- recognise. On a fleet with no hosts yet, this inserts nothing and the first
-- build is approved explicitly — the clean path.
--
-- ────────────────────────────────────────────────────────────────────────────
-- DECISION RECORD — read this before deleting or "cleaning up" the seeded rows.
--
-- On 2026-08-26 the founder was shown this exact trade-off and chose to KEEP
-- THE SEED: a one-time grandfathering of whatever was already running, rather
-- than a fleet-wide quarantine and payout freeze on deploy day (which is what
-- seeding nothing would have caused — see the paragraph above).
--
-- So the rows this INSERT creates were NEVER independently verified by anyone.
-- They are trusted for one reason only: they were already inside the fleet at
-- the moment the door was closed. That is a deliberate, accepted risk with a
-- known expiry — it is meant to be reviewed and cleared, not to become
-- permanent by forgetting.
--
-- If you are reading this months later: the 'grandfathered …' note on a row is
-- the ONLY record that the build behind it was accepted on trust. A row still
-- carrying that note has not been checked by a human yet. Checking them is in
-- ops/deploy/AGENT-APPROVAL.md.
-- ────────────────────────────────────────────────────────────────────────────
INSERT INTO approved_agents (sha256, agent_version, note)
SELECT DISTINCT h.agent_sha256, h.agent_version,
       'grandfathered at fail-closed cutover (migration 0017) — REVIEW: not independently verified'
FROM hosts h
WHERE h.agent_sha256 IS NOT NULL
  AND h.agent_sha256 <> ''
  AND h.status <> 'RETIRED'
ON CONFLICT (sha256) DO NOTHING;
