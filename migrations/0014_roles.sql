-- 0014_roles.sql — Phase 5 multi-admin roles (Δ10 / 5.3).
-- Adds a role tier without disturbing the is_admin bit the launch path uses:
--   user    — default; no admin surfaces
--   support — read-only admin (fleet view, billing/payout views) for ops help
--   admin   — full control (mutations, role management)
-- is_admin stays authoritative for the 'admin' capability (every existing
-- check keeps working); role adds the read-only 'support' tier on top.
ALTER TABLE accounts ADD COLUMN role text NOT NULL DEFAULT 'user'
    CHECK (role IN ('user','support','admin'));
UPDATE accounts SET role='admin' WHERE is_admin=true;
