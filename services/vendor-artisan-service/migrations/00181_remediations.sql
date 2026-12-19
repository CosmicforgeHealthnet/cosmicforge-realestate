-- +goose Up
-- Remediation acknowledges a finding. Unlike a successful appeal it never
-- changes the historical decision or the reported quality metrics.
CREATE TABLE provider_remediations (
 id uuid PRIMARY KEY,
 report_id uuid NOT NULL REFERENCES provider_feedback(id),
 facts jsonb NOT NULL CHECK(jsonb_typeof(facts)='object'),
 source_case_id uuid NOT NULL REFERENCES provider_feedback_cases(admin_case),
 proposed_by uuid NOT NULL REFERENCES domain_accounts(id),
 listing_version bigint NOT NULL CHECK(listing_version>1),
 listing_digest text NOT NULL CHECK(listing_digest ~ '^[0-9a-f]{64}$'),
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(report_id,listing_version), UNIQUE(id,report_id)
);
CREATE TRIGGER provider_remediation_fixed BEFORE UPDATE OR DELETE ON provider_remediations
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TABLE provider_remediation_cases (
 id uuid PRIMARY KEY,
 report_id uuid NOT NULL REFERENCES provider_feedback(id),
 state text NOT NULL CHECK(state IN ('PENDING','REJECTED','VERIFIED','SUPERSEDED')),
 admin_case uuid UNIQUE,
 admin_version bigint,
 maker uuid,
 checker uuid,
 next_attempt timestamptz DEFAULT now(),
 decided_at timestamptz,
 FOREIGN KEY(id,report_id) REFERENCES provider_remediations(id,report_id),
 CHECK (maker<>checker),
 CHECK ((state='PENDING')=(next_attempt IS NOT NULL)),
 CHECK (state='PENDING' OR (state='SUPERSEDED' AND decided_at IS NOT NULL AND admin_version IS NULL AND maker IS NULL AND checker IS NULL) OR (admin_case IS NOT NULL AND admin_version IS NOT NULL AND admin_version>0 AND maker IS NOT NULL AND checker IS NOT NULL AND decided_at IS NOT NULL))
);
CREATE UNIQUE INDEX provider_remediation_active ON provider_remediation_cases(report_id) WHERE state IN ('PENDING','VERIFIED');
CREATE INDEX provider_remediation_due ON provider_remediation_cases(next_attempt,id) WHERE next_attempt IS NOT NULL;
-- Pending corrective action is an open obligation. A verified plan never
-- discharges a warranty, a payment or another dispute.
ALTER VIEW provider_open_commitments RENAME TO provider_before_remediations;
CREATE VIEW provider_open_commitments AS
 SELECT * FROM provider_before_remediations
 UNION ALL SELECT f.workspace_id,f.role,'REMEDIATION',c.id
 FROM provider_remediation_cases c JOIN provider_feedback f ON f.id=c.report_id
 WHERE c.state='PENDING';

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_remediations) THEN RAISE EXCEPTION 'retain corrective action history'; END IF;
END
$$;
-- +goose StatementEnd
DROP VIEW provider_open_commitments;
ALTER VIEW provider_before_remediations RENAME TO provider_open_commitments;
DROP TABLE provider_remediation_cases,provider_remediations;
