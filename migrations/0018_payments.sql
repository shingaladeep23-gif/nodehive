-- 0018_payments.sql — PAY-1: the inbound money path (Razorpay).
--
--
-- Until now NodeHive could compute what every customer owed and collect none of
-- it: credits reached account_credits only when the founder hand-ran
-- ops/sql/credit.sql. This adds the record of an actual inbound payment.
--
-- account_credits REMAINS THE ONLY LEDGER. A payment does not carry a balance;
-- it records an attempt to buy credit, and on success writes exactly one row
-- into account_credits — the same table, the same shape, that the manual SQL
-- writes. Balance is still SUM(account_credits.amount_usd) and nothing else.

CREATE TABLE payments (
    id            uuid PRIMARY KEY,
    account_id    uuid NOT NULL REFERENCES accounts(id),
    provider      text NOT NULL DEFAULT 'razorpay',

    -- Provider identifiers. order_id is minted when we create the order;
    -- payment_id arrives with the webhook.
    --
    -- payment_id UNIQUE IS THE IDEMPOTENCY GUARANTEE: a redelivered webhook
    -- cannot produce a second credit for the same payment, whether or not the
    -- provider sends a usable event id, and whether or not events arrive in
    -- order. Everything else is defence in depth around this constraint.
    order_id      text NOT NULL UNIQUE,
    payment_id    text UNIQUE,

    -- What the customer buys, and what they were actually charged. Both are
    -- stored: amount_usd is what lands in the ledger, amount_minor/currency is
    -- what the provider processed, and keeping them apart makes an FX or
    -- rounding dispute answerable after the fact.
    amount_usd    numeric(12,4) NOT NULL CHECK (amount_usd > 0),
    amount_minor  bigint        NOT NULL CHECK (amount_minor > 0),
    currency      text          NOT NULL,

    status        text NOT NULL DEFAULT 'CREATED'
        CHECK (status IN ('CREATED','PAID','FAILED','REFUNDED')),

    -- Set exactly once, when the credit row is written. Its presence is the
    -- proof that money became balance; its absence on a PAID row is the
    -- "charged but not credited" case, which must never be silent.
    credit_id     uuid REFERENCES account_credits(id),
    failure_reason text,

    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX payments_account_idx ON payments (account_id, created_at DESC);
CREATE INDEX payments_status_idx  ON payments (status);

-- Every webhook we accept, recorded before it is acted on. This is the audit
-- trail and the second line of dedup: signature-valid deliveries land here even
-- when they change nothing, so a redelivery storm or an unrecognised event type
-- is visible rather than inferred.
CREATE TABLE payment_webhook_events (
    id           uuid PRIMARY KEY,
    provider     text NOT NULL DEFAULT 'razorpay',
    -- The provider's event id when it sends one, else a content hash. UNIQUE,
    -- so an exact redelivery is detected here too.
    event_key    text NOT NULL UNIQUE,
    event_type   text NOT NULL,
    order_id     text,
    payment_id   text,
    outcome      text NOT NULL,          -- what Decide() chose, verbatim
    received_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX payment_webhook_events_payment_idx ON payment_webhook_events (payment_id);

-- A PAID payment with no credit_id means the customer was charged and did not
-- get their balance. Nothing should ever match this view; it exists so that if
-- something does, it is found by looking rather than by a support ticket.
CREATE VIEW payments_needing_attention AS
    SELECT p.id, p.account_id, p.order_id, p.payment_id, p.amount_usd,
           p.status, p.created_at, p.updated_at,
           CASE
             WHEN p.status = 'PAID' AND p.credit_id IS NULL THEN 'charged_but_not_credited'
             WHEN p.status = 'REFUNDED' AND p.credit_id IS NULL THEN 'refunded_without_original_credit'
             ELSE 'stuck_pending'
           END AS problem
    FROM payments p
    WHERE (p.status = 'PAID'     AND p.credit_id IS NULL)
       OR (p.status = 'REFUNDED' AND p.credit_id IS NULL)
       OR (p.status = 'CREATED'  AND p.created_at < now() - interval '24 hours');
