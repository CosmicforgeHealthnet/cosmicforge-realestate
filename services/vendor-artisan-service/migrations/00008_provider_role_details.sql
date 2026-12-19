-- +goose Up
ALTER TABLE provider_role_applications
    ADD COLUMN details jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(details) = 'object'),
    ADD COLUMN version bigint NOT NULL DEFAULT 1 CHECK (version > 0);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM provider_role_applications WHERE details <> '{}'::jsonb) THEN
        RAISE EXCEPTION 'provider role details are in use; retain the additive schema';
    END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE provider_role_applications DROP COLUMN details, DROP COLUMN version;
