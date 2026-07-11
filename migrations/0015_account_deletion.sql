-- 0015_account_deletion.sql — Phase 4.6 privacy / GDPR right-to-erasure.
-- Deleting an account scrubs PII in place but KEEPS the account row and the
-- append-only financial/audit records (events R-30, usage_lines, invoices,
-- payouts, host_earnings) — legitimate-interest retention for billing + fraud.
-- deleted_at marks the erasure; disabled_at (existing) blocks all auth.
ALTER TABLE accounts ADD COLUMN deleted_at timestamptz;
-- host_agreement_at: recorded when a customer first enrolls a host (the click-
-- through Host Agreement acceptance, T&S). NULL = never hosted.
ALTER TABLE accounts ADD COLUMN host_agreement_at timestamptz;
