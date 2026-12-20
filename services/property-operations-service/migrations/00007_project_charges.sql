-- +goose Up
CREATE TABLE property_operations.project_charges (
    id uuid PRIMARY KEY,
    source_domain text NOT NULL CHECK (source_domain IN ('individual-owner','business-operations')),
    sponsor_id uuid NOT NULL,
    grant_id uuid NOT NULL,
    line_id uuid NOT NULL,
    payable_id uuid NOT NULL,
    approval_id uuid NOT NULL,
    approval_digest text NOT NULL CHECK (approval_digest ~ '^[0-9a-f]{64}$'),
    digest text NOT NULL UNIQUE CHECK (digest ~ '^[0-9a-f]{64}$'),
    schedule_digest text NOT NULL CHECK (schedule_digest ~ '^[0-9a-f]{64}$'),
    amount_minor bigint NOT NULL CHECK (amount_minor BETWEEN 1 AND 9000000000000000),
    charge jsonb NOT NULL,
    authorized_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (source_domain,sponsor_id,approval_id),
    UNIQUE (source_domain,sponsor_id,approval_digest)
);
CREATE INDEX project_charges_scope ON property_operations.project_charges(source_domain,sponsor_id,grant_id,line_id,payable_id);

-- +goose Down
-- +goose StatementBegin
DO $guard$
BEGIN
    IF EXISTS (SELECT FROM property_operations.project_charges) THEN
        RAISE EXCEPTION 'retain authorized project charges and reconcile with Payment';
    END IF;
END
$guard$;
-- +goose StatementEnd
DROP TABLE property_operations.project_charges;
