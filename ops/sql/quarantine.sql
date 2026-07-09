-- quarantine.sql — founder procedures for attestation quarantine (Track S #5, Q3).
-- The alerter sets quarantined_at + payout_hold and decrements reputation on a
-- failed-attestation edge. Recovery is NEVER automatic: investigate first
-- (ops/runbooks/incident-response.md), then clear explicitly here.

-- 1. What is quarantined right now, and why (last attestation as reported):
SELECT id, name, status, attested_ok, attested_at, quarantined_at, payout_hold,
       reputation, attestation
FROM hosts WHERE quarantined_at IS NOT NULL;

-- 2. Clear a quarantine after investigation (keeps the reputation dent):
-- UPDATE hosts SET quarantined_at = NULL, payout_hold = false, updated_at = now()
-- WHERE id = '<host-id>';

-- 3. Optionally restore reputation once trust is re-established over time:
-- UPDATE hosts SET reputation = LEAST(100, reputation + 20), updated_at = now()
-- WHERE id = '<host-id>';

-- 4. Pin the fleet's approved agent builds (empty table = bootstrap, any sha
--    passes; first insert turns enforcement on fleet-wide):
-- INSERT INTO approved_agents (sha256, agent_version) VALUES ('<sha256-of-release-binary>', 'v1.2.3');
