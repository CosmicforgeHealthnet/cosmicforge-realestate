-- +goose Up
-- Freeze the evidence set when a report is filed, including product versions
-- created before this migration. Never accept arbitrary cross-workspace IDs.
CREATE TABLE vendor_recall_evidence (
 recall_id uuid NOT NULL REFERENCES vendor_recall_cases(id),
 media_id uuid NOT NULL REFERENCES vendor_product_uploads(media_id),
 purpose text NOT NULL CHECK (purpose IN ('IMAGE','SAFETY','CERTIFICATION')),
 due_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 attempts bigint NOT NULL DEFAULT 0,
 retained_at timestamptz,
 released_at timestamptz,
 PRIMARY KEY (recall_id,media_id),
 CHECK(released_at IS NULL OR retained_at IS NOT NULL)
);
CREATE INDEX vendor_recall_evidence_due ON vendor_recall_evidence(due_at,recall_id) WHERE released_at IS NULL;
-- +goose StatementBegin
CREATE FUNCTION record_recall_evidence(report uuid) RETURNS void LANGUAGE sql AS $$
 INSERT INTO vendor_recall_evidence(recall_id,media_id,purpose)
 SELECT c.id,u.media_id,u.purpose FROM vendor_recall_cases c
 JOIN vendor_products p ON p.id=c.product_id
 JOIN vendor_product_versions v ON v.product_id=p.id AND v.version=c.product_version
 JOIN vendor_product_uploads u ON u.workspace_id=p.workspace_id
 WHERE c.id=report AND
 ((u.purpose='IMAGE' AND v.payload->'media_ids' ? u.media_id::text)
 OR (u.purpose='SAFETY' AND v.payload->'attributes'->'safety_document_refs' ? u.media_id::text)
 OR (u.purpose='CERTIFICATION' AND v.payload->'attributes'->'certification_refs' ? u.media_id::text))
 ON CONFLICT DO NOTHING
$$;
-- +goose StatementEnd
SELECT record_recall_evidence(id) FROM vendor_recall_cases WHERE state<>'CLEARED';
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM vendor_recall_evidence) THEN RAISE EXCEPTION 'retain recall evidence receipts'; END IF;
END $$;
-- +goose StatementEnd
DROP FUNCTION record_recall_evidence(uuid);
DROP TABLE vendor_recall_evidence;
