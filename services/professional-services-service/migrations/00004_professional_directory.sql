-- +goose Up
-- PM-08 (S12-04): a verified professional may list itself in the platform
-- directory so owners, businesses and their delegated managers can find it.
-- Listing details never touch the verified credential.
ALTER TABLE professional_profiles
    ADD COLUMN display_name   text     CHECK (display_name IS NULL OR length(display_name) BETWEEN 2 AND 120),
    ADD COLUMN regions        text[]   NOT NULL DEFAULT '{}' CHECK (cardinality(regions) <= 30),
    ADD COLUMN languages      text[]   NOT NULL DEFAULT '{}' CHECK (cardinality(languages) <= 10),
    ADD COLUMN fee_from_minor bigint   CHECK (fee_from_minor IS NULL OR fee_from_minor > 0),
    ADD COLUMN fee_currency   text     CHECK (fee_currency IS NULL OR fee_currency ~ '^[A-Z]{3}$'),
    ADD COLUMN listed         boolean  NOT NULL DEFAULT false,
    ADD CONSTRAINT professional_fee_pair CHECK ((fee_from_minor IS NULL) = (fee_currency IS NULL)),
    ADD CONSTRAINT professional_listed_named CHECK (NOT listed OR display_name IS NOT NULL AND cardinality(regions) > 0);
CREATE INDEX professional_directory ON professional_profiles (profession, state) WHERE listed;

-- +goose Down
DROP INDEX professional_directory;
ALTER TABLE professional_profiles DROP CONSTRAINT professional_listed_named, DROP CONSTRAINT professional_fee_pair,
    DROP COLUMN listed, DROP COLUMN fee_currency, DROP COLUMN fee_from_minor, DROP COLUMN languages, DROP COLUMN regions, DROP COLUMN display_name;
