-- 0002_fleet.sql — instance_types (+seed), images (one-CURRENT), hosts (+port_cursor), gpus
-- UNIFIED_DESIGN §6; audit correction 1 (hosts.port_cursor stores the R-11 cursor).

CREATE TABLE instance_types (
    id             text PRIMARY KEY,                 -- 'rtx4090.1x' (R-07)
    gpu_model      text NOT NULL,
    vcpus          integer NOT NULL,
    ram_mb         integer NOT NULL,
    disk_gb        integer NOT NULL,
    price_usd_hour numeric(8,4) NOT NULL,            -- display only; founder-gated (R-04)
    created_at     timestamptz NOT NULL DEFAULT now()
);
-- Exactly ONE seed row at launch (R-05/R-06):
INSERT INTO instance_types (id, gpu_model, vcpus, ram_mb, disk_gb, price_usd_hour)
VALUES ('rtx4090.1x', 'RTX 4090 24GB', 28, 49152, 500, 0.60);

CREATE TABLE images (
    filename        text PRIMARY KEY,
    sha256          text NOT NULL,
    driver_version  text,
    virtual_size_gb integer,
    file_size_mb    integer,
    status          text NOT NULL CHECK (status IN ('TESTING','CURRENT','SUPERSEDED','REVOKED')),
    built_at        timestamptz,
    notes           text,
    created_at      timestamptz NOT NULL DEFAULT now()
);
-- Exactly one CURRENT fleet-wide (R-10):
CREATE UNIQUE INDEX images_one_current ON images (status) WHERE status = 'CURRENT';

CREATE TABLE hosts (
    id                          uuid PRIMARY KEY,
    name                        text UNIQUE NOT NULL,
    status                      text NOT NULL CHECK (status IN ('ENROLLING','ONLINE','OFFLINE','DRAINING','RETIRED')),
    instance_type_id            text NOT NULL REFERENCES instance_types(id),
    enrollment_token_hash       text,
    enrollment_token_expires_at timestamptz,         -- 72 h
    agent_token_hash            text UNIQUE,         -- nullable: R-18 fast revoke
    wg_pubkey                   text,
    port_block_start            integer UNIQUE NOT NULL
        CHECK (port_block_start % 1000 = 0 AND port_block_start >= 20000 AND port_block_start <= 59000),
    port_block_size             integer NOT NULL DEFAULT 1000,
    port_cursor                 integer,             -- R-11 cursor (audit correction 1); last allocated port
    disk_budget_gb              integer NOT NULL,    -- founder figure, auto-corrected from first heartbeat (R-15)
    agent_version               text,
    agent_sha256                text,                -- R-37
    last_heartbeat_at           timestamptz,
    wg_handshake_age_s          integer,
    disk_free_gb                double precision,
    disk_total_gb               double precision,
    preflight_errors            jsonb NOT NULL DEFAULT '[]',
    drift                       jsonb NOT NULL DEFAULT '[]',
    images_ok                   jsonb NOT NULL DEFAULT '[]',
    created_at                  timestamptz NOT NULL DEFAULT now(),
    updated_at                  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE gpus (
    id          uuid PRIMARY KEY,
    host_id     uuid NOT NULL REFERENCES hosts(id),
    pci_address text NOT NULL,
    model       text NOT NULL,
    vram_mb     integer NOT NULL,
    status      text NOT NULL CHECK (status IN ('AVAILABLE','ALLOCATED','FAULTY')),
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (host_id, pci_address)
);
CREATE INDEX gpus_host_available_idx ON gpus (host_id) WHERE status = 'AVAILABLE';
