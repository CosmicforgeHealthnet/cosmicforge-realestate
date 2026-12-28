-- Drawings and building models, and uploads that continue after a broken
-- connection. Nothing changes for files that are already here.

-- +goose Up
ALTER TABLE retention_rules DROP CONSTRAINT retention_rules_media_class_check,
 ADD CONSTRAINT retention_rules_media_class_check CHECK (media_class IN ('IMAGE','VIDEO','DOCUMENT','VERIFICATION_DOCUMENT','DESIGN_MODEL'));
INSERT INTO retention_rules (media_class, min_retention_days, auto_delete_rejected_after_days) VALUES ('DESIGN_MODEL', 0, 7);
ALTER TABLE upload_sessions ADD COLUMN part_size bigint CHECK (part_size > 0), ADD COLUMN storage_upload_id text,
 ADD CONSTRAINT upload_sessions_parts CHECK (storage_upload_id IS NULL OR part_size IS NOT NULL);
CREATE INDEX upload_sessions_unfinished ON upload_sessions (expires_at) WHERE status = 'EXPIRED' AND storage_upload_id IS NOT NULL;

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM media_objects WHERE media_class = 'DESIGN_MODEL') OR EXISTS(SELECT FROM upload_sessions WHERE storage_upload_id IS NOT NULL) THEN
  RAISE EXCEPTION 'retain drawings, models and unfinished uploads';
 END IF;
END $$;
-- +goose StatementEnd
DROP INDEX upload_sessions_unfinished;
ALTER TABLE upload_sessions DROP CONSTRAINT upload_sessions_parts, DROP COLUMN storage_upload_id, DROP COLUMN part_size;
DELETE FROM retention_rules WHERE media_class = 'DESIGN_MODEL';
ALTER TABLE retention_rules DROP CONSTRAINT retention_rules_media_class_check,
 ADD CONSTRAINT retention_rules_media_class_check CHECK (media_class IN ('IMAGE','VIDEO','DOCUMENT','VERIFICATION_DOCUMENT'));
