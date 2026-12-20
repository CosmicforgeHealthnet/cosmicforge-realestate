-- +goose Up
ALTER TABLE maintenance_requests DROP CONSTRAINT maintenance_requests_responsibility_check,
 ADD CHECK(responsibility IN ('PENDING_REVIEW','OWNER','TENANT','SHARED','WARRANTY','INSURER'));

CREATE TABLE maintenance_payer_references(
 id uuid PRIMARY KEY,
 request_id uuid NOT NULL REFERENCES maintenance_requests(id),
 request_version bigint NOT NULL CHECK(request_version>0),
 claim_id uuid REFERENCES insurance_claims(id),
 quote_id uuid REFERENCES maintenance_quotes(id),
 tenant_ref uuid,
 terms jsonb,
 digest text UNIQUE CHECK(digest ~ '^[0-9a-f]{64}$'),
 state text NOT NULL CHECK(state IN ('CLAIM_RECORDED','PENDING','DECLINED','ACCEPTED','COMMITTED','SUPERSEDED')),
 decided_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK((claim_id IS NOT NULL AND quote_id IS NULL AND tenant_ref IS NULL AND terms IS NULL AND digest IS NULL AND state IN ('CLAIM_RECORDED','SUPERSEDED'))
 OR (claim_id IS NULL AND quote_id IS NOT NULL AND tenant_ref IS NOT NULL AND terms IS NOT NULL AND digest IS NOT NULL
 AND state<>'CLAIM_RECORDED' AND (terms->>'owner_minor')::bigint>0 AND (terms->>'resident_minor')::bigint>0
 AND (terms->>'request_id')::uuid=request_id AND (terms->>'quote_id')::uuid=quote_id))
);
CREATE UNIQUE INDEX one_maintenance_payer ON maintenance_payer_references(request_id)
 WHERE state IN ('CLAIM_RECORDED','PENDING','ACCEPTED','COMMITTED');

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM maintenance_payer_references) THEN RAISE EXCEPTION 'retain maintenance payer decisions'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE maintenance_payer_references;
ALTER TABLE maintenance_requests DROP CONSTRAINT maintenance_requests_responsibility_check,
 ADD CHECK(responsibility IN ('PENDING_REVIEW','OWNER','TENANT','SHARED','WARRANTY'));
