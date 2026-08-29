-- 0019_dual_currency.sql — PAY-2. Founder ruling 2026-08-26: price in INR for
-- Indian customers, USD for everyone else, rather than absorbing FX drift.
--
-- Currency was previously an unstated assumption. Every money column was named
-- *_usd and nothing recorded what a number actually meant, so the first INR row
-- written would have silently become "a USD amount that happens to be 83x too
-- big". This migration makes currency EXPLICIT on every money row, LABELS every
-- existing row as the USD it always was, and — the important part — makes a
-- currency mismatch impossible at the database level rather than by convention.

-- ---------------------------------------------------------------------------
-- 1. The currency vocabulary.
-- ---------------------------------------------------------------------------
CREATE TABLE currencies (
    code        text PRIMARY KEY CHECK (code ~ '^[A-Z]{3}$'),
    symbol      text NOT NULL,
    minor_units integer NOT NULL DEFAULT 2
);
INSERT INTO currencies (code, symbol, minor_units) VALUES
    ('USD', '$', 2),
    ('INR', '₹', 2);

-- ---------------------------------------------------------------------------
-- 2. Currency lives on the ACCOUNT, decided once and stored.
--
-- Deliberately not re-derived per request from an IP or a header: a customer's
-- currency must not change because they travelled, and a price that moves
-- mid-session is indefensible. billing_country is what it was derived FROM
-- (captured at signup); billing_currency is the decision, and only an admin
-- changes it afterwards.
-- ---------------------------------------------------------------------------
ALTER TABLE accounts
    ADD COLUMN billing_country  text,
    ADD COLUMN billing_currency text NOT NULL DEFAULT 'USD' REFERENCES currencies(code);

-- ---------------------------------------------------------------------------
-- 3. THE GUARD: a customer can never be charged in one currency and credited
--    in another.
--
-- This composite UNIQUE is not for lookups — it exists so the money tables can
-- carry a FOREIGN KEY on (account_id, currency). That makes "the charge
-- currency, the credit currency, and the account's currency are the same
-- thing" a fact the database enforces on every INSERT, not a rule some future
-- handler has to remember. A mismatched write fails loudly instead of quietly
-- creating a refund case.
-- ---------------------------------------------------------------------------
ALTER TABLE accounts ADD CONSTRAINT accounts_id_currency_key UNIQUE (id, billing_currency);

-- ---------------------------------------------------------------------------
-- 4. Price lists — one row per (instance type, currency).
--
-- Replaces the single implicit-USD instance_types.price_usd_hour as the source
-- of truth for what to CHARGE. The old column is retained and still drives
-- display ordering, but pricing now reads from here.
-- ---------------------------------------------------------------------------
CREATE TABLE instance_type_prices (
    instance_type_id text NOT NULL REFERENCES instance_types(id) ON DELETE CASCADE,
    currency         text NOT NULL REFERENCES currencies(code),
    price_hour       numeric(12,4) NOT NULL CHECK (price_hour > 0),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (instance_type_id, currency)
);

-- Seed the USD list from the prices that already existed: labelling what was
-- already true, which is safer than code that assumes it.
INSERT INTO instance_type_prices (instance_type_id, currency, price_hour)
SELECT id, 'USD', price_usd_hour FROM instance_types
ON CONFLICT DO NOTHING;

-- NO INR ROWS ARE SEEDED, DELIBERATELY.
-- The founder approved the dual-currency approach but has not yet supplied INR
-- prices, and inventing them — or converting the USD numbers at a rate picked
-- here — is exactly the silent mis-charge this migration exists to prevent.
-- Until INR prices are inserted, an INR account sees no purchasable instance
-- types and cannot launch one. That is the intended fail-closed behaviour, and
-- it mirrors how a payment is refused when its currency has no configured rate.
--
-- To go live in INR, insert one row per instance type, e.g.:
--   INSERT INTO instance_type_prices (instance_type_id, currency, price_hour)
--   VALUES ('rtx4090.1x', 'INR', <founder's number>);

-- ---------------------------------------------------------------------------
-- 5. Explicit currency on every money row, backfilled to the USD it always was.
-- ---------------------------------------------------------------------------

-- Customer credit ledger — the single source of balance.
ALTER TABLE account_credits
    ADD COLUMN currency text NOT NULL DEFAULT 'USD' REFERENCES currencies(code);
ALTER TABLE account_credits ADD CONSTRAINT account_credits_currency_matches_account
    FOREIGN KEY (account_id, currency) REFERENCES accounts (id, billing_currency);
COMMENT ON COLUMN account_credits.amount_usd IS
    'Amount denominated in this row''s currency column. The _usd suffix is historical '
    '(pre-0019, when every amount was implicitly USD); read currency, not the name.';

-- Inbound payments (0018). Pinning this to the account currency is what makes
-- "charged in one currency, credited in another" impossible.
ALTER TABLE payments ADD CONSTRAINT payments_currency_matches_account
    FOREIGN KEY (account_id, currency) REFERENCES accounts (id, billing_currency);

-- Metered usage.
ALTER TABLE usage_lines
    ADD COLUMN currency text NOT NULL DEFAULT 'USD' REFERENCES currencies(code);
ALTER TABLE usage_lines ADD CONSTRAINT usage_lines_currency_matches_account
    FOREIGN KEY (account_id, currency) REFERENCES accounts (id, billing_currency);
COMMENT ON COLUMN usage_lines.amount_usd IS
    'Amount denominated in this row''s currency column; the _usd suffix is historical.';
COMMENT ON COLUMN usage_lines.price_usd_hour IS
    'Hourly price denominated in this row''s currency column; the _usd suffix is historical.';

-- Invoices.
ALTER TABLE invoices
    ADD COLUMN currency text NOT NULL DEFAULT 'USD' REFERENCES currencies(code);
ALTER TABLE invoices ADD CONSTRAINT invoices_currency_matches_account
    FOREIGN KEY (account_id, currency) REFERENCES accounts (id, billing_currency);

-- Spend cap is an amount too, and it is compared against usage_lines — so it is
-- read in the account's own currency. No column needed (it hangs off accounts,
-- which now carries billing_currency), but say so.
COMMENT ON COLUMN accounts.spend_cap_usd IS
    'Monthly spend cap denominated in the account''s billing_currency; the _usd '
    'suffix is historical. Compared against usage_lines in the same currency.';

-- ---------------------------------------------------------------------------
-- 6. Host earnings become per-currency.
--
-- A single host can serve a USD renter and an INR renter in the same week.
-- Summing both into one gross figure would produce a meaningless number and a
-- wrong payout, so earnings are now keyed by currency as well: one row per
-- (host, period, currency).
-- ---------------------------------------------------------------------------
ALTER TABLE host_earnings
    ADD COLUMN currency text NOT NULL DEFAULT 'USD' REFERENCES currencies(code);

-- Widen the uniqueness that ON CONFLICT depends on. The old constraint would
-- have collapsed a host's USD and INR earnings onto one row.
ALTER TABLE host_earnings DROP CONSTRAINT IF EXISTS host_earnings_host_id_period_start_key;
DROP INDEX IF EXISTS host_earnings_host_id_period_start_key;
ALTER TABLE host_earnings
    ADD CONSTRAINT host_earnings_host_period_currency_key UNIQUE (host_id, period_start, currency);
COMMENT ON COLUMN host_earnings.gross_usd IS
    'Gross denominated in this row''s currency column; the _usd suffix is historical.';
COMMENT ON COLUMN host_earnings.host_share_usd IS
    'Host share denominated in this row''s currency column; the _usd suffix is historical.';

-- Payouts are intentionally NOT altered here: the payout rail is a separate
-- decision the founder has not made, and PAY-2 is inbound only.
