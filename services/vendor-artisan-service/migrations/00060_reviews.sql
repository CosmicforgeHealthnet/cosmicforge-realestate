-- +goose Up
CREATE TABLE provider_feedback(
 id uuid PRIMARY KEY,
 kind text NOT NULL CHECK(kind IN ('REVIEW','RESPONSE','REPORT','APPEAL')),
 parent_id uuid REFERENCES provider_feedback(id),
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 role text NOT NULL CHECK(role IN ('VENDOR','ARTISAN')),
 category_case_id uuid NOT NULL REFERENCES provider_category_verification_cases(id),
 listing_id uuid NOT NULL,
 source_kind text NOT NULL CHECK(source_kind IN ('ORDER_LINE','RENTAL','CUSTOM_ORDER','BOOKING')),
 source_id uuid NOT NULL,
 buyer_ref uuid NOT NULL,
 author_role text NOT NULL CHECK(author_role IN ('BUYER','PROVIDER')),
 author_ref uuid NOT NULL,
 dimensions jsonb NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(dimensions)='object'),
 detail text NOT NULL CHECK(length(detail) BETWEEN 3 AND 1500),
 signal text NOT NULL DEFAULT '',
 evidence uuid[] NOT NULL DEFAULT '{}',
 provenance jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 CHECK((parent_id IS NULL)=(kind IN ('REVIEW','REPORT'))),
 CHECK((signal='')=(kind<>'REPORT'))
);
CREATE UNIQUE INDEX provider_feedback_unique ON provider_feedback(source_kind,source_id,kind,signal) WHERE kind IN ('REVIEW','REPORT');
CREATE UNIQUE INDEX provider_feedback_child ON provider_feedback(parent_id,kind) WHERE parent_id IS NOT NULL;
CREATE INDEX provider_feedback_evidence ON provider_feedback USING gin(evidence);
CREATE INDEX provider_feedback_listing_signal ON provider_feedback(listing_id,signal) WHERE signal<>'';
CREATE INDEX provider_feedback_item ON provider_feedback(role,listing_id,id);
CREATE INDEX provider_feedback_actor ON provider_feedback(buyer_ref,id);
CREATE INDEX provider_feedback_workspace ON provider_feedback(workspace_id,id);
CREATE TRIGGER provider_feedback_fixed BEFORE UPDATE OR DELETE ON provider_feedback FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TABLE provider_feedback_cases(
 feedback_id uuid PRIMARY KEY REFERENCES provider_feedback(id),
 admin_case uuid UNIQUE,
 decision text CHECK(decision IN ('KEEP','REMOVE','RESTRICT','CLEARED','OVERTURNED','UPHELD')),
 proposed_by uuid, decided_by uuid,
 decided_at timestamptz,
 next_attempt timestamptz NOT NULL DEFAULT now(),
 CHECK(proposed_by<>decided_by),
 CHECK(decision IS NULL OR (decided_at IS NOT NULL AND admin_case IS NOT NULL AND proposed_by IS NOT NULL AND decided_by IS NOT NULL))
);
CREATE INDEX provider_feedback_pending ON provider_feedback_cases(next_attempt) WHERE decision IS NULL;
CREATE TABLE provider_feedback_restrictions(
 category_case_id uuid PRIMARY KEY REFERENCES provider_category_verification_cases(id),
 grant_version bigint NOT NULL, applied_at timestamptz NOT NULL DEFAULT now()
);
-- Appeal decisions are separate immutable records. Never rewrite a review,
-- its evidence or the original outcome.
CREATE VIEW provider_feedback_status AS
 SELECT f.*,c.admin_case,c.decision,c.decided_at,
 CASE WHEN a.decision='OVERTURNED' THEN CASE c.decision WHEN 'KEEP' THEN 'REMOVE' WHEN 'REMOVE' THEN 'KEEP'
 WHEN 'CLEARED' THEN 'RESTRICT' WHEN 'RESTRICT' THEN 'CLEARED' END ELSE c.decision END AS effective_decision,
 child.id AS appeal_id
 FROM provider_feedback f JOIN provider_feedback_cases c ON c.feedback_id=f.id
 LEFT JOIN provider_feedback child ON child.parent_id=f.id AND child.kind='APPEAL'
 LEFT JOIN provider_feedback_cases a ON a.feedback_id=child.id;
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_feedback) THEN RAISE EXCEPTION 'retain review and investigation history'; END IF;
END
$$;
-- +goose StatementEnd
DROP VIEW provider_feedback_status;
DROP TABLE provider_feedback_restrictions,provider_feedback_cases,provider_feedback;
