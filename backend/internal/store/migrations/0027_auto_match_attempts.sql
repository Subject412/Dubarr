-- 0027: persisted automatic-match retry schedule per import_queue row.
--
-- Additive forward migration. schema.sql mirrors 0001_initial.sql and is not edited.
-- auto_match_attempts counts automatic-match attempts started for the row;
-- auto_match_last_attempt_at is the UTC DATETIME ("YYYY-MM-DD HH:MM:SS") of the
-- last started attempt. Both are reset to 0/NULL when an operator identifies or
-- edits the row, or when a row returns to pending approval.
ALTER TABLE import_queue ADD COLUMN auto_match_attempts INTEGER NOT NULL DEFAULT 0;
ALTER TABLE import_queue ADD COLUMN auto_match_last_attempt_at DATETIME;
CREATE INDEX IF NOT EXISTS idx_import_queue_auto_match
    ON import_queue(status, auto_match_last_attempt_at);
