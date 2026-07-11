-- 0013_catalog.sql — Phase 4 dynamic multi-class catalog (REN-6 / Δ3).
-- The single-class launch (rtx4090.1x) becomes a catalog keyed by the GPU the
-- agent actually reports at register: catalog.ClassForGPU maps a detected model
-- to one of these rows and the register handler stamps hosts.instance_type_id
-- from it (like disk_budget auto-correct, R-15). Prices remain founder-gated
-- (R-04, display basis until B1); vcpu/ram/disk are per-class proof shapes.
--
-- gpu_class groups the whole line (used by the availability/earnings surfaces);
-- ordering is by capability so the catalog reads sensibly. is_selfserve gates
-- which classes a self-serve host may auto-assign to (all true for now; a
-- founder can retire a class from self-serve without deleting history).
ALTER TABLE instance_types ADD COLUMN is_selfserve boolean NOT NULL DEFAULT true;

INSERT INTO instance_types (id, gpu_model, vcpus, ram_mb, disk_gb, price_usd_hour) VALUES
  ('rtx3060.1x',  'RTX 3060 12GB',  8,  16384, 200, 0.15),
  ('rtx3070.1x',  'RTX 3070 8GB',   8,  16384, 200, 0.20),
  ('rtx3080.1x',  'RTX 3080 10GB',  12, 24576, 300, 0.28),
  ('rtx3090.1x',  'RTX 3090 24GB',  16, 32768, 400, 0.40),
  ('rtx4070.1x',  'RTX 4070 12GB',  12, 24576, 300, 0.30),
  ('rtx4080.1x',  'RTX 4080 16GB',  16, 32768, 400, 0.45),
  ('rtx4090.24g', 'RTX 4090 24GB',  28, 49152, 500, 0.60),
  ('rtxa4000.1x', 'RTX A4000 16GB', 12, 32768, 400, 0.35),
  ('gpu.generic', 'NVIDIA GPU',     8,  16384, 200, 0.10)
ON CONFLICT (id) DO NOTHING;
