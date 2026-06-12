-- 0004_pin_column.sql — persist the R-13 admin host pin (audit A-1): a pinned
-- create must survive a control-plane restart, or gate/canary evidence is
-- silently invalid. Additive-only.

ALTER TABLE instances ADD COLUMN pinned_host_id uuid REFERENCES hosts(id);
