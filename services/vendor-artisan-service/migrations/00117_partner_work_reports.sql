-- +goose Up
-- Freeze the report before crossing the Business boundary. Reconciliation
-- can read back a committed assignment but must never send a new transition.
CREATE TABLE artisan_partner_work_reports (
    id uuid PRIMARY KEY,
    work_request_id uuid NOT NULL REFERENCES work_requests(id),
    actor_id uuid NOT NULL,
    operation text NOT NULL CHECK (operation IN ('ACCEPT','DECLINE','ARRIVE','COMPLETE')),
    request_hash text NOT NULL CHECK(length(request_hash)=64),
    evidence_refs jsonb NOT NULL CHECK(jsonb_typeof(evidence_refs)='array'),
    warranty_days integer NOT NULL CHECK(warranty_days BETWEEN 0 AND 3650),
    requested_at timestamptz NOT NULL DEFAULT now(),
    check_at timestamptz NOT NULL DEFAULT now() + interval '30 seconds',
    source_version bigint CHECK(source_version>0),
    resolved_at timestamptz,
    UNIQUE (work_request_id,operation)
);
CREATE INDEX artisan_partner_work_pending ON artisan_partner_work_reports(check_at,id) WHERE resolved_at IS NULL;

-- +goose Down
DROP TABLE artisan_partner_work_reports;
