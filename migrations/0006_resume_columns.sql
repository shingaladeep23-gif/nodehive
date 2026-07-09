-- 0006_resume_columns.sql — Track S #4 resume orchestration
-- (design/execution/track-s-checkpoint-resume.md §2). Both columns are NULL on
-- every normal row; non-NULL marks a resume-pending/resumed instance:
--   resume_image_version — origin image at host loss; placement constrains to
--     hosts still holding it (PlaceResume/CompatClass) and stamps it instead of
--     CURRENT, so the checkpoint lands on a driver/CUDA-compatible host.
--   resume_checkpoint — opaque object-key prefix of the renter-encrypted
--     checkpoints ('checkpoints/nh-<8hex>/'), forwarded in the CREATE payload.

ALTER TABLE instances
    ADD COLUMN resume_image_version text,
    ADD COLUMN resume_checkpoint    text;
