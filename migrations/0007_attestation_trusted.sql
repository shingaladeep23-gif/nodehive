-- 0007_attestation_trusted.sql — Track S #5 attestation + reputation, #6 Trusted tier
-- (design/execution/track-s-checkpoint-resume.md §1a/§2a). All columns are inert
-- until an agent reports attestation; old agents leave them NULL and nothing fires.

ALTER TABLE hosts
    ADD COLUMN attestation    jsonb,        -- last measured config as reported
    ADD COLUMN attested_ok    boolean,      -- CP verdict; NULL = never attested
    ADD COLUMN attested_at    timestamptz,
    -- Q3 teeth (R-41): set by the alerter on a failed-attestation edge; cleared
    -- ONLY by founder SQL after investigation (auto-clear would let a tampered
    -- host silently regain trust by reverting).
    ADD COLUMN quarantined_at timestamptz,
    ADD COLUMN payout_hold    boolean NOT NULL DEFAULT false,
    -- v1 scoring: starts 100, -20 per failed-attestation edge (floor 0);
    -- refined in Phase 4 T&S. Trusted tier requires >= 80.
    ADD COLUMN reputation     integer NOT NULL DEFAULT 100;

-- Fleet-approved agent binaries (founder SQL, like the images registry).
-- Empty table = bootstrap mode: any sha passes (TOFU until releases are pinned).
CREATE TABLE approved_agents (
    sha256        text PRIMARY KEY,
    agent_version text,
    added_at      timestamptz NOT NULL DEFAULT now()
);

-- Trusted tier (Q4: attested consumer hosts only): renter-chosen at create.
ALTER TABLE instances
    ADD COLUMN trusted boolean NOT NULL DEFAULT false;
