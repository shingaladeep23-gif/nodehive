-- 0021_metering_period_indexes.sql — DB-1/DB-2 hot-path review finding.
--
-- usage_lines and host_earnings each carry exactly one non-PK index today
-- (usage_lines_account_period_idx / host_earnings_owner_idx, both 0010/0011),
-- and both lead with account_id / owner_account_id. The metering engine's own
-- hourly-forever readers do not filter on those leading columns:
--
--   RunInvoices: SELECT account_id, currency, SUM(amount_usd) FROM usage_lines
--                WHERE period_start=$1 GROUP BY account_id, currency
--   RunPayouts:  SELECT owner_account_id, SUM(host_share_usd) FROM host_earnings
--                WHERE period_start=$1 AND owner_account_id IS NOT NULL
--                GROUP BY owner_account_id
--
-- period_start is not the leading column of either existing index, so neither
-- query can range-scan on it. This runs every hour, for the current AND
-- previous ISO week, against tables that 0015_account_deletion.sql commits to
-- retaining forever (billing/audit legitimate interest) — the mismatch never
-- shrinks and the scan cost only grows with the lifetime row count.
--
-- REASONING, NOT MEASUREMENT: there is no live Postgres on this box (service
-- stopped, starting needs Administrator) — nobody has run EXPLAIN against
-- these queries. This migration is justified purely by index column order vs.
-- query predicate shape, which is a static fact independent of data volume.
-- Verify against CI's real postgres:16 container (.github/workflows/pr.yml)
-- or the next live environment before treating the benefit as proven.
--
-- Additive only: CREATE INDEX, no ALTER, no DROP, no table rewrite.

CREATE INDEX usage_lines_period_idx
    ON usage_lines (period_start, account_id, currency);

-- Partial, mirroring the existing WHERE owner_account_id IS NOT NULL
-- predicate RunPayouts already applies (and the same partial-index style
-- already used elsewhere in this schema, e.g. gpus_host_available_idx,
-- images_one_current) — an owner-less (founder-curated) host never appears
-- in a payout query, so its rows would be dead weight in a full index.
CREATE INDEX host_earnings_period_idx
    ON host_earnings (period_start, owner_account_id)
    WHERE owner_account_id IS NOT NULL;

-- ---------------------------------------------------------------------------
-- NOT included, with reasoning (DB-2 coordination note): backend-eng is
-- landing BILL-1 in metering.go this cycle to make RunInvoices DEBIT
-- account_credits instead of only reading it, so the applied balance stops
-- being silently re-granted every period. Checked whether that changes
-- anything proposed above:
--
--   - usage_lines / host_earnings (above): UNCHANGED. BILL-1 touches
--     account_credits and invoices, not usage_lines or host_earnings. The
--     query shape this migration targets (RunInvoices' and RunPayouts' own
--     period_start-filtered reads) does not involve account_credits at all.
--     I checked and this migration's two indexes are unaffected by BILL-1.
--
--   - account_credits' existing read index — account_credits_acct_idx
--     (account_id), 0011_money.sql — already leads with account_id, which is
--     exactly what the balance query (SUM(amount_usd) WHERE account_id=$1 AND
--     currency=$2, used by both RunInvoices and GET /v1/billing) filters on.
--     A new debit row per invoice is just another row under the same
--     account_id; it does not change what that index needs to serve. I
--     checked and it is unaffected.
--
--   - What I am NOT adding here: a uniqueness guard on account_credits (e.g.
--     a partial unique index on invoice_id) to make a debit idempotent
--     against RunInvoices' own idempotent re-runs (hourly ticker + the admin
--     billing-run endpoint both recompute the same period, per DB-1 finding
--     3). That would be a real DB-level safeguard for exactly the kind of
--     race this review is about — but it depends on the exact shape of the
--     debit write BILL-1 is landing (one row per invoice? upsert keyed on
--     invoice_id? something else?), which is being decided in metering.go
--     right now, out of my read/boundary this cycle. Guessing a constraint
--     shape here risks colliding with whatever BILL-1 adds itself. Flagging
--     for god/backend-eng to close explicitly once BILL-1's write shape is
--     final, rather than inventing one now.
-- ---------------------------------------------------------------------------
