-- 0016_orchestrator.sql — orchestrator engine: gateway auto-peering +
-- connection session accounting (design/execution/orchestrator-engine.md).
-- Additive; does not touch the instance FSM or the /agent/* wire.

-- A gateway VPS: the single encrypted ingress for a shard of hosts. Enrolls
-- like a host (one-time token -> nh_gw_ steady-state token). port_range_* is the
-- public-port space it owns (default the full 20000-59999 for the first, single
-- gateway; multi-gateway sharding assigns disjoint ranges in increment 2).
CREATE TABLE gateways (
    id                    uuid PRIMARY KEY,
    name                  text UNIQUE NOT NULL,
    region                text,
    public_host           text,                       -- gw.nodehive.io (DNS renters SSH to)
    wg_pubkey             text,                        -- reported at register
    enrollment_token_hash text,
    enrollment_token_expires_at timestamptz,
    gw_token_hash         text UNIQUE,                 -- nullable: fast revoke
    port_range_start      integer NOT NULL DEFAULT 20000,
    port_range_end        integer NOT NULL DEFAULT 59999,
    last_seen_at          timestamptz,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now()
);

-- Each host is assigned to one gateway and gets a stable WireGuard IP from the
-- orchestrator's pool (10.77.0.0/16 -> ~65k hosts). Both allocated at register.
ALTER TABLE hosts ADD COLUMN gateway_id uuid REFERENCES gateways(id);
ALTER TABLE hosts ADD COLUMN wg_ip text UNIQUE;

-- One row per renter TCP connection to an instance's SSH port, reported by the
-- gateway (the single ingress). Source IPs are HASHED (privacy). ended_at NULL
-- = still open. This is the "hours connected / joined / disconnected" ledger.
CREATE TABLE connection_sessions (
    id           uuid PRIMARY KEY,
    instance_id  uuid NOT NULL REFERENCES instances(id),
    account_id   uuid NOT NULL REFERENCES accounts(id),
    gateway_id   uuid REFERENCES gateways(id),
    public_port  integer NOT NULL,
    src_ip_hash  text NOT NULL,                        -- sha256(src_ip) — never the raw IP
    started_at   timestamptz NOT NULL,
    ended_at     timestamptz,
    bytes_in     bigint NOT NULL DEFAULT 0,
    bytes_out    bigint NOT NULL DEFAULT 0,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX connection_sessions_instance_idx ON connection_sessions (instance_id, started_at DESC);
CREATE INDEX connection_sessions_account_idx  ON connection_sessions (account_id, started_at DESC);
-- At most one OPEN session per (gateway, public_port) — a new open closes any
-- stale one first (idempotent gateway reporting).
CREATE UNIQUE INDEX connection_sessions_one_open ON connection_sessions (gateway_id, public_port)
    WHERE ended_at IS NULL;
