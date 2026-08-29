-- 0020_inr_prices.sql — PAY-3. The INR price list.
--
-- Migration 0019 built the two-price-list mechanism and deliberately seeded NO
-- INR rows, which left every INR account inert by design. This fills the list,
-- so INR customers can see and buy. The fail-closed behaviour that made the
-- empty table safe is UNCHANGED: /v1/instance-types still INNER JOINs the
-- caller's currency, and metering still skips-and-logs rather than pricing at
-- zero. Filling the table is not a reason to relax the guard.

-- ---------------------------------------------------------------------------
-- 1. RECORD THE BASIS, not just the results.
--
-- A price list with no recorded basis becomes unreviewable folklore within a
-- quarter, and "reviewed quarterly" is meaningless without a written-down rate
-- and a due date. This table is that record: what the prices were derived from,
-- by whom, when, and when someone must look again.
-- ---------------------------------------------------------------------------
CREATE TABLE price_basis (
    currency      text PRIMARY KEY REFERENCES currencies(code),
    base_currency text NOT NULL REFERENCES currencies(code),
    -- Units of `currency` per 1 unit of `base_currency`.
    rate          numeric(12,4) NOT NULL CHECK (rate > 0),
    -- How the converted figure was turned into a shelf price.
    rounding      text NOT NULL,
    set_at        timestamptz NOT NULL DEFAULT now(),
    set_by        text NOT NULL,
    review_due    date NOT NULL,
    note          text
);

COMMENT ON TABLE price_basis IS
    'Why each non-base price list is the number it is. Read this BEFORE changing '
    'any price in instance_type_prices: the rows there are derived from the rate '
    'here, and changing one without the other silently decouples them.';

INSERT INTO price_basis (currency, base_currency, rate, rounding, set_by, review_due, note) VALUES
    ('INR', 'USD', 83.0000, 'round to nearest whole rupee',
     'founder ruling 2026-08-26 (via god, PAY-3)',
     DATE '2026-11-26',
     'FIXED rate, deliberately NOT a live rate: a live rate makes shelf prices '
     'wobble daily and invoices impossible to explain. Anchor figure the founder '
     'approved: Rs 50/hour for rtx4090 (= round(0.60 * 83) = round(49.80)), which '
     'is what fixes the rounding rule. Re-derive with '
     'money.ConvertAtFixedRate(usd, rate) — see the executable table in '
     'controlplane/internal/money/money_test.go (TestINRPriceListDerivation).');

-- ---------------------------------------------------------------------------
-- 2. The INR price list: every USD class converted at 83 and rounded to the
--    nearest whole rupee. One rule, no special cases, reproduces the founder's
--    anchor exactly.
--
--    type            USD     x83     INR    move
--    gpu.generic     0.10    8.30      8    -3.6%   <- see note below
--    rtx3060.1x      0.15   12.45     12    -3.6%   <- see note below
--    rtx3070.1x      0.20   16.60     17    +2.4%   <- see note below
--    rtx3080.1x      0.28   23.24     23    -1.0%
--    rtx4070.1x      0.30   24.90     25    +0.4%
--    rtxa4000.1x     0.35   29.05     29    -0.2%
--    rtx3090.1x      0.40   33.20     33    -0.6%
--    rtx4080.1x      0.45   37.35     37    -0.9%
--    rtx4090.1x      0.60   49.80     50    +0.4%   <- founder's anchor
--    rtx4090.24g     0.60   49.80     50    +0.4%
--
--    NOTE ON THE THREE CHEAPEST CLASSES: at Rs 8-17/hour a single rupee is a
--    large fraction of the price, so whole-rupee rounding moves those three by
--    2.4-3.6% where every other class moves by under 1%. This is flagged rather
--    than smoothed: half-rupee pricing (Rs 8.50, Rs 12.50, Rs 16.50) would
--    tighten it, at the cost of prices that read less like prices. That is a
--    founder call, not a silent adjustment made here.
-- ---------------------------------------------------------------------------
INSERT INTO instance_type_prices (instance_type_id, currency, price_hour, updated_at) VALUES
    ('gpu.generic',  'INR',      8.0000, now()),
    ('rtx3060.1x',   'INR',     12.0000, now()),
    ('rtx3070.1x',   'INR',     17.0000, now()),
    ('rtx3080.1x',   'INR',     23.0000, now()),
    ('rtx4070.1x',   'INR',     25.0000, now()),
    ('rtxa4000.1x',  'INR',     29.0000, now()),
    ('rtx3090.1x',   'INR',     33.0000, now()),
    ('rtx4080.1x',   'INR',     37.0000, now()),
    ('rtx4090.1x',   'INR',     50.0000, now()),
    ('rtx4090.24g',  'INR',     50.0000, now())
ON CONFLICT (instance_type_id, currency) DO UPDATE
    SET price_hour = EXCLUDED.price_hour, updated_at = now();

-- ---------------------------------------------------------------------------
-- 3. FOUNDER RULING ON HOST SHARE.
--
-- The initially proposed figures were "Rs 50/hour rental" and "Rs 32 per billed
-- GPU-hour", with the 65% host split carrying over unchanged. Those three
-- could not all be true at once (65% of Rs 50 is Rs 32.50).
--
-- The founder ruled (via MONEY-3) to publish Rs 32.50. This requires no code
-- change, because the host share is not stored — it is computed from the rental 
-- by metering.HostSharePct. The system will correctly pay Rs 32.50 based on 
-- the Rs 50 rental.
-- ---------------------------------------------------------------------------
