-- 0005_events_index.sql — additive index for the R-25 founder credit query and
-- general event-pair lookups (host.offline/host.online windows, instance
-- lifetimes). Additive-only (expand/contract); no data change.

CREATE INDEX IF NOT EXISTS events_entity_time_idx
    ON events (entity_type, entity_id, event_type, occurred_at);
