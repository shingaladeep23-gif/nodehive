-- 0011_money.sql — Phase 4 money layer (BIZ-1 charge half + HOST-5 payouts).
-- Everything materializes from the append-only events ledger via the metering
-- engine; nothing charges or disburses on its own — the records are what a
-- rail worker / founder acts on. Rails-agnostic (R-42 open): payout_accounts
-- store a method + opaque details, not a specific processor.

-- Host earnings: the host's 65% share (R-04) of billed GPU-seconds served on
-- that host in an ISO week, net of the host's own downtime (same credited
-- seconds the renter isn't charged for). owner_account_id NULL = founder-curated
-- host (no payout). Recomputed idempotently like usage_lines.
CREATE TABLE host_earnings (
    id               uuid PRIMARY KEY,
    host_id          uuid NOT NULL REFERENCES hosts(id),
    owner_account_id uuid REFERENCES accounts(id),
    period_start     timestamptz NOT NULL,
    period_end       timestamptz NOT NULL,
    gpu_seconds      bigint NOT NULL,               -- billable minus credited, served here
    gross_usd        numeric(12,4) NOT NULL,        -- renter-billed value of that time
    host_share_usd   numeric(12,4) NOT NULL,        -- gross * 0.65
    computed_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (host_id, period_start)
);
CREATE INDEX host_earnings_owner_idx ON host_earnings (owner_account_id, period_start);

-- Where a host owner gets paid. Rails-agnostic: method in {razorpayx,wise,mor,
-- manual}, details is opaque (UPI/IBAN/etc), verified_at gated by KYC later.
CREATE TABLE payout_accounts (
    account_id  uuid PRIMARY KEY REFERENCES accounts(id),
    method      text NOT NULL,
    details     jsonb NOT NULL,
    verified_at timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

-- Weekly payout per owner account = sum of that account's host_earnings for the
-- period. HELD when any of the account's hosts is on a payout hold (attestation
-- quarantine, Track S #5). Disbursement itself is out of band (rail worker
-- flips PAID); this table is the payable ledger.
CREATE TABLE payouts (
    id           uuid PRIMARY KEY,
    account_id   uuid NOT NULL REFERENCES accounts(id),
    period_start timestamptz NOT NULL,
    period_end   timestamptz NOT NULL,
    amount_usd   numeric(12,4) NOT NULL,
    status       text NOT NULL DEFAULT 'PENDING'
        CHECK (status IN ('PENDING','HELD','PAID','FAILED')),
    hold_reason  text,
    created_at   timestamptz NOT NULL DEFAULT now(),
    paid_at      timestamptz,
    UNIQUE (account_id, period_start)
);

-- Prepaid credit ledger (append-only): balance = SUM(amount_usd). Positive =
-- top-up / promo / unreachable-window goodwill; negative = applied to an invoice.
CREATE TABLE account_credits (
    id         uuid PRIMARY KEY,
    account_id uuid NOT NULL REFERENCES accounts(id),
    amount_usd numeric(12,4) NOT NULL,
    reason     text NOT NULL,
    invoice_id uuid,                                -- set when a debit applies to an invoice
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX account_credits_acct_idx ON account_credits (account_id);

-- Renter weekly invoice = sum of usage_lines for the period, minus applied
-- credit. status PENDING until a payment integration marks it PAID.
CREATE TABLE invoices (
    id                  uuid PRIMARY KEY,
    account_id          uuid NOT NULL REFERENCES accounts(id),
    period_start        timestamptz NOT NULL,
    period_end          timestamptz NOT NULL,
    gross_usd           numeric(12,4) NOT NULL,
    credits_applied_usd numeric(12,4) NOT NULL DEFAULT 0,
    net_usd             numeric(12,4) NOT NULL,
    status              text NOT NULL DEFAULT 'PENDING'
        CHECK (status IN ('PENDING','PAID','VOID')),
    computed_at         timestamptz NOT NULL DEFAULT now(),
    UNIQUE (account_id, period_start)
);

-- Monthly spend cap (USD). NULL = uncapped. Enforced at instance create.
ALTER TABLE accounts ADD COLUMN spend_cap_usd numeric(12,2);
