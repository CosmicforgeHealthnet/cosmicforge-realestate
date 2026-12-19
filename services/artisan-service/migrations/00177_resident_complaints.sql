-- +goose Up
-- Existing buyers, managers and workers retain their prior uniqueness rule.
-- A resident's own report must neither block nor expose another resident's.
DROP INDEX provider_feedback_unique;
CREATE UNIQUE INDEX provider_feedback_unique ON provider_feedback(source_kind,source_id,kind,signal)
 WHERE kind IN ('REVIEW','REPORT') AND NOT provenance ? 'resident_scope';
CREATE UNIQUE INDEX resident_complaint_unique ON provider_feedback(source_id,author_ref,(provenance->>'resident_scope'),signal)
 WHERE kind='REPORT' AND provenance ? 'resident_scope';

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_feedback WHERE provenance ? 'resident_scope') THEN
  RAISE EXCEPTION 'retain individual resident complaints';
 END IF;
END $$;
-- +goose StatementEnd
DROP INDEX resident_complaint_unique;
DROP INDEX provider_feedback_unique;
CREATE UNIQUE INDEX provider_feedback_unique ON provider_feedback(source_kind,source_id,kind,signal)
 WHERE kind IN ('REVIEW','REPORT');
