-- +goose Up
ALTER TABLE provider_workspaces
    ADD COLUMN legal_name text CHECK (length(legal_name) BETWEEN 2 AND 160),
    ADD COLUMN registration_country text CHECK (registration_country ~ '^[A-Z]{2}$'),
    ADD COLUMN registration_registry text CHECK (registration_registry ~ '^[A-Z][A-Z0-9_]{1,39}$'),
    ADD COLUMN registration_number text CHECK (registration_number ~ '^[A-Z0-9][A-Z0-9/-]{1,63}$'),
    ADD COLUMN version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    ADD CONSTRAINT provider_workspace_registry_complete CHECK (
        (registration_country IS NULL AND registration_registry IS NULL AND registration_number IS NULL) OR
        (legal_type='BUSINESS' AND legal_name IS NOT NULL AND registration_country IS NOT NULL AND registration_registry IS NOT NULL AND registration_number IS NOT NULL)
    );

ALTER TABLE provider_workspace_verification_cases
    ADD CONSTRAINT provider_workspace_verification_ref_uniq UNIQUE (workspace_id,verification_id);

CREATE TABLE provider_verified_business_registrations (
    country            text NOT NULL,
    registry           text NOT NULL,
    registration_no    text NOT NULL,
    workspace_id       uuid NOT NULL UNIQUE REFERENCES provider_workspaces(id),
    verification_id    uuid NOT NULL UNIQUE,
    recorded_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (country,registry,registration_no),
    FOREIGN KEY (workspace_id,verification_id) REFERENCES provider_workspace_verification_cases(workspace_id,verification_id)
);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM provider_workspaces WHERE legal_name IS NOT NULL) THEN
        RAISE EXCEPTION 'provider legal details are in use; retain the additive schema';
    END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE provider_verified_business_registrations;
ALTER TABLE provider_workspace_verification_cases DROP CONSTRAINT provider_workspace_verification_ref_uniq;
ALTER TABLE provider_workspaces
    DROP COLUMN legal_name, DROP COLUMN registration_country, DROP COLUMN registration_registry,
    DROP COLUMN registration_number, DROP COLUMN version;
