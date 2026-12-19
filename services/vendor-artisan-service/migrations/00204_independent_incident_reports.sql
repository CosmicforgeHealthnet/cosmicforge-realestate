-- +goose Up
-- 177 accidentally restored the pre-63 blanket report key for non-residents.
-- Preserve the separate resident key. Each party can report the same harm.
DROP INDEX provider_feedback_unique;
CREATE UNIQUE INDEX provider_feedback_unique ON provider_feedback(source_kind,source_id) WHERE kind='REVIEW';
DROP INDEX provider_report_unique;
CREATE UNIQUE INDEX provider_report_unique ON provider_feedback(source_kind,source_id,signal,author_role,author_ref)
 WHERE kind='REPORT' AND NOT provenance ? 'resident_scope'
 AND signal NOT IN ('ACCIDENT','INJURY','PROPERTY_DAMAGE','LOSS','UNSAFE_WORK');

-- +goose Down
-- Rebuilding the prior unique keys aborts the transaction if independent
-- reports exist. Never merge reporters or discard incident evidence.
DROP INDEX provider_report_unique;
CREATE UNIQUE INDEX provider_report_unique ON provider_feedback(source_kind,source_id,signal,author_role,author_ref)
 WHERE kind='REPORT' AND signal NOT IN ('ACCIDENT','INJURY','PROPERTY_DAMAGE','LOSS','UNSAFE_WORK');
DROP INDEX provider_feedback_unique;
CREATE UNIQUE INDEX provider_feedback_unique ON provider_feedback(source_kind,source_id,kind,signal)
 WHERE kind IN ('REVIEW','REPORT') AND NOT provenance ? 'resident_scope';
