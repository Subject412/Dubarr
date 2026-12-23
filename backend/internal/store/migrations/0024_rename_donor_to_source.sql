-- 0024: rename the two donor-named columns to the source vocabulary (issue #553).
--
-- Forward-only; plain RENAME COLUMN, values unchanged. Sign convention stays
-- offset_ms = t_target - t_source. Applied migrations 0001-0023 and
-- backend/schema.sql stay frozen.
ALTER TABLE vault_sets RENAME COLUMN donor_label TO source_label;
ALTER TABLE sync_hints RENAME COLUMN donor_shift_ms TO source_shift_ms;
