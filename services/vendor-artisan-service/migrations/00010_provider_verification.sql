-- +goose Up
CREATE TABLE provider_workspace_verification_cases (
    id                 uuid PRIMARY KEY,
    workspace_id       uuid NOT NULL REFERENCES provider_workspaces(id),
    requirement_key    text NOT NULL CHECK (requirement_key IN ('IDENTITY','BUSINESS_REGISTRATION')),
    subject_id         uuid NOT NULL,
    opened_by          uuid NOT NULL REFERENCES domain_accounts(id),
    verification_id    uuid UNIQUE,
    evidence_media_ids uuid[] NOT NULL CHECK (cardinality(evidence_media_ids) BETWEEN 1 AND 10),
    created_at         timestamptz NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, requirement_key),
    CHECK ((requirement_key='IDENTITY' AND subject_id=opened_by) OR (requirement_key='BUSINESS_REGISTRATION' AND subject_id=workspace_id))
);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM provider_workspace_verification_cases) THEN
        RAISE EXCEPTION 'provider verification has case history; retain the additive schema';
    END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE provider_workspace_verification_cases;
