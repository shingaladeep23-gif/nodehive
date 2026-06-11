-- 0003_instances_commands_events.sql — instances, commands, events
-- UNIFIED_DESIGN §6. Double allocation and two in-flight commands MUST be constraint
-- violations, never app bugs (§2.1 scheduler step 6).

CREATE TABLE instances (
    id                    uuid PRIMARY KEY,
    account_id            uuid NOT NULL REFERENCES accounts(id),
    name                  text,
    state                 text NOT NULL CHECK (state IN
        ('REQUESTED','SCHEDULED','PROVISIONING','RUNNING','DELETING','DESTROYED','FAILED')),
    error_message         text,
    instance_type_id      text NOT NULL REFERENCES instance_types(id),
    image_version         text,                       -- stamped from images.CURRENT at scheduling (R-10); NOT NULL from SCHEDULED on (app-enforced: REQUESTED rows precede placement)
    ssh_public_key        text NOT NULL,              -- snapshot at create
    host_key_fingerprints jsonb,                      -- from CREATE result detail (R-28)
    host_id               uuid REFERENCES hosts(id),
    gpu_id                uuid REFERENCES gpus(id),
    ssh_port              integer,
    placement_attempts    integer NOT NULL DEFAULT 0,
    delete_requested      boolean NOT NULL DEFAULT false,
    requeue_deadline      timestamptz,
    destroyed_at          timestamptz,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX instances_account_state_idx ON instances (account_id, state);
CREATE INDEX instances_requested_idx ON instances (state) WHERE state = 'REQUESTED';
CREATE INDEX instances_host_active_idx ON instances (host_id) WHERE state NOT IN ('DESTROYED','FAILED');
-- Port backstop (§5.2):
CREATE UNIQUE INDEX instances_host_port_active ON instances (host_id, ssh_port)
    WHERE state NOT IN ('DESTROYED','FAILED');

CREATE TABLE commands (
    id            uuid PRIMARY KEY,
    host_id       uuid NOT NULL REFERENCES hosts(id),
    instance_id   uuid NOT NULL REFERENCES instances(id),
    type          text NOT NULL CHECK (type IN ('CREATE_VM','DELETE_VM','REBOOT_VM')),
    payload       jsonb NOT NULL,
    status        text NOT NULL CHECK (status IN ('PENDING','ACKED','DONE','FAILED')),
    attempts      integer NOT NULL DEFAULT 0,
    max_attempts  integer NOT NULL,                  -- CREATE=3 (R-14), DELETE=5, REBOOT=3
    acked_at      timestamptz,
    finished_at   timestamptz,
    result        jsonb,
    error_message text,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
-- At most one in-flight command per instance (§4.3):
CREATE UNIQUE INDEX commands_one_in_flight ON commands (instance_id)
    WHERE status IN ('PENDING','ACKED');
CREATE INDEX commands_host_pending_idx ON commands (host_id) WHERE status IN ('PENDING','ACKED');

CREATE TABLE events (
    id          bigserial PRIMARY KEY,
    occurred_at timestamptz NOT NULL DEFAULT now(),
    actor_type  text NOT NULL,                       -- customer|admin|agent|system
    actor_id    text,
    entity_type text NOT NULL,
    entity_id   text,
    event_type  text NOT NULL,
    payload     jsonb
);
-- Append-only: no UPDATE/DELETE grants (R-30). Revocation is meaningful for non-superuser
-- runtime roles; recorded here so the runtime-role migration carries it forward.
REVOKE UPDATE, DELETE ON events FROM PUBLIC;
