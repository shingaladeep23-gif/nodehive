-- 0010_usage_lines.sql — Phase 4.1 (BIZ-1) shadow-billing metering.
-- One row per instance per ISO week (UTC, Monday 00:00), recomputed
-- idempotently from the append-only events ledger — the ledger stays the
-- source of truth; these rows are a materialization the founder compares
-- against manual weekly statements during the >= 2-week shadow window.
-- NOTHING charges off this table until shadow-billing is signed off.

CREATE TABLE usage_lines (
    id                uuid PRIMARY KEY,
    account_id        uuid NOT NULL REFERENCES accounts(id),
    instance_id       uuid NOT NULL REFERENCES instances(id),
    period_start      timestamptz NOT NULL,          -- ISO week start (UTC Monday)
    period_end        timestamptz NOT NULL,
    billable_seconds  bigint NOT NULL,               -- running time inside the period
    credited_seconds  bigint NOT NULL,               -- host-unreachable overlap (R-25)
    price_usd_hour    numeric(10,4) NOT NULL,        -- catalog price at compute time
    amount_usd        numeric(12,4) NOT NULL,        -- (billable-credited)/3600 * price
    computed_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (instance_id, period_start)
);
CREATE INDEX usage_lines_account_period_idx ON usage_lines (account_id, period_start);
