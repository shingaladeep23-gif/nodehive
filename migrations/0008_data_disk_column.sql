-- 0008_data_disk_column.sql — Track S 2.5 (encryption default-ON, Δ2).
-- Stamps the encrypted data-volume size on the instance row at scheduling, so
-- (a) the R-15 disk-budget clause can count data volumes (flipping the default
-- on would otherwise consume budget the scheduler never accounted for), and
-- (b) a resume re-provisions the same size even if the fleet default changed.
-- NULL = placed before this feature (counted as 0, exactly as before).

ALTER TABLE instances
    ADD COLUMN data_disk_gb integer;
