-- +goose Up
ALTER TABLE provider_onboarding_flows ADD CONSTRAINT provider_onboarding_flow_workspace_key UNIQUE (id,workspace_id);

CREATE TABLE provider_category_verification_cases (
    id                  uuid PRIMARY KEY,
    workspace_id        uuid NOT NULL,
    application_flow_id uuid NOT NULL,
    provider_role       text NOT NULL CHECK (provider_role IN ('VENDOR','ARTISAN')),
    category_key        text NOT NULL CHECK (category_key LIKE lower(provider_role) || '/%'),
    opened_by           uuid NOT NULL,
    verification_id     uuid UNIQUE,
    evidence_media_ids  uuid[] NOT NULL CHECK (cardinality(evidence_media_ids) BETWEEN 1 AND 10),
    created_at          timestamptz NOT NULL DEFAULT now(),
    UNIQUE (workspace_id,provider_role,category_key),
    FOREIGN KEY (workspace_id,opened_by) REFERENCES provider_workspace_memberships(workspace_id,account_id),
    FOREIGN KEY (application_flow_id,workspace_id) REFERENCES provider_onboarding_flows(id,workspace_id),
    FOREIGN KEY (application_flow_id,provider_role) REFERENCES provider_role_applications(flow_id,role)
);

CREATE TABLE provider_category_verification_uploads (
    media_id            uuid PRIMARY KEY,
    workspace_id        uuid NOT NULL,
    application_flow_id uuid NOT NULL,
    provider_role       text NOT NULL CHECK (provider_role IN ('VENDOR','ARTISAN')),
    category_key        text NOT NULL CHECK (category_key LIKE lower(provider_role) || '/%'),
    opened_by           uuid NOT NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (workspace_id,opened_by) REFERENCES provider_workspace_memberships(workspace_id,account_id),
    FOREIGN KEY (application_flow_id,workspace_id) REFERENCES provider_onboarding_flows(id,workspace_id),
    FOREIGN KEY (application_flow_id,provider_role) REFERENCES provider_role_applications(flow_id,role)
);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM provider_category_verification_cases) OR EXISTS (SELECT 1 FROM provider_category_verification_uploads) THEN
        RAISE EXCEPTION 'provider category verification has case history; retain the additive schema';
    END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE provider_category_verification_uploads,provider_category_verification_cases;
ALTER TABLE provider_onboarding_flows DROP CONSTRAINT provider_onboarding_flow_workspace_key;
