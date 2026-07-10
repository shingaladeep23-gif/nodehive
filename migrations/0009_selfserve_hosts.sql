-- 0009_selfserve_hosts.sql — M4A-3 self-serve host onboarding (= HOST-1 for
-- Linux self-serve; design/execution/m4a-windows-host-platform.md §1c).
--
-- Approval gate: self-serve hosts take the exact curated path — ENROLLING →
-- (agent registers) → DRAINING → founder review → admin ONLINE flip. DRAINING
-- hosts receive no placements, so PENDING_REVIEW needs no new status: the
-- review queue is "account-owned hosts still DRAINING".

-- Owner column: NULL = founder-curated host (pre-M4A-3 rows, byte-identical).
ALTER TABLE hosts
    ADD COLUMN account_id uuid REFERENCES accounts(id);

-- Per-account host quota (anti-flooding; founder raises after contact).
ALTER TABLE accounts
    ADD COLUMN host_quota integer NOT NULL DEFAULT 2;

-- Device-authorization flow (RFC-8628-style) for the desktop host app: the
-- app polls with the device code; the user approves the user code in a
-- browser session at /activate; the poll then mints a per-device nh_live_
-- API key. Codes are stored hashed (device) / plaintext (user code — it is
-- a short-lived pairing code typed by the user, not a bearer secret).
CREATE TABLE device_authorizations (
    id               uuid PRIMARY KEY,
    device_code_hash text UNIQUE NOT NULL,
    user_code        text UNIQUE NOT NULL,
    account_id       uuid REFERENCES accounts(id),  -- set at approval
    status           text NOT NULL DEFAULT 'PENDING'
        CHECK (status IN ('PENDING','APPROVED','DENIED','CONSUMED')),
    created_at       timestamptz NOT NULL DEFAULT now(),
    expires_at       timestamptz NOT NULL
);
