-- 0001_accounts_auth.sql — accounts, email_verifications, sessions, api_keys, ssh_keys
-- UNIFIED_DESIGN §6. Additive-only migration history; rollback is a code symlink flip, never SQL.

CREATE EXTENSION IF NOT EXISTS citext;

CREATE TABLE accounts (
    id                 uuid PRIMARY KEY,
    email              citext UNIQUE NOT NULL,
    password_hash      text NOT NULL,                -- argon2id (64 MB, t=3)
    email_verified_at  timestamptz,
    is_admin           boolean NOT NULL DEFAULT false,
    instance_quota     integer NOT NULL DEFAULT 1,
    disabled_at        timestamptz,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE email_verifications (
    token_hash  text PRIMARY KEY,                    -- SHA-256 of the emailed token
    account_id  uuid NOT NULL REFERENCES accounts(id),
    expires_at  timestamptz NOT NULL,                -- 24 h, single-use
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
    token_hash  text PRIMARY KEY,                    -- SHA-256 of 256-bit random
    account_id  uuid NOT NULL REFERENCES accounts(id),
    expires_at  timestamptz NOT NULL,                -- 30-day sliding
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sessions_account_idx ON sessions (account_id);

CREATE TABLE api_keys (
    id           uuid PRIMARY KEY,
    account_id   uuid NOT NULL REFERENCES accounts(id),
    name         text NOT NULL,
    token_hash   text UNIQUE NOT NULL,               -- SHA-256 of nh_live_<32B>
    last_used_at timestamptz,
    revoked_at   timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE ssh_keys (
    id          uuid PRIMARY KEY,
    account_id  uuid NOT NULL REFERENCES accounts(id),
    name        text NOT NULL,
    public_key  text NOT NULL,
    fingerprint text NOT NULL,                       -- SHA-256
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (account_id, fingerprint)
);
-- Cap of 5 keys/account is app-enforced -> 422 on the 6th (R-19).
