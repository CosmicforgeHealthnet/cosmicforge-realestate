-- +goose Up
-- Signed reports that a property's own service accepted into its passport.
-- The passport itself belongs to Property Operations; this service keeps the
-- link to the report and the current standing of the report behind it.
CREATE TABLE passport_components (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), report_id uuid NOT NULL REFERENCES reports(id), series_id uuid NOT NULL, mandate_id uuid NOT NULL REFERENCES mandates(id),
    source text NOT NULL CHECK (source IN ('individual-owner','business-operations')), property_ref uuid NOT NULL, kind text NOT NULL, title text NOT NULL, public_summary text NOT NULL, visibility text NOT NULL CHECK (visibility IN ('OWNER','BUYER','PUBLIC')), manifest_digest text NOT NULL,
    standing text NOT NULL CHECK (standing IN ('CURRENT','BLOCKING','INCONCLUSIVE','EXPIRED','SUPERSEDED','WITHDRAWN','QUARANTINED','SIGNER_RESTRICTED')), contributed_by uuid NOT NULL REFERENCES domain_accounts(id),
    consented_by text NOT NULL DEFAULT '', consented_at timestamptz, decided_by text NOT NULL DEFAULT '', decided_at timestamptz, holder_id uuid, holder_org uuid, end_reason text NOT NULL DEFAULT '',
    state text NOT NULL CHECK (state IN ('PROPOSED','ACCEPTED','REJECTED','WITHDRAWN','REVOKED','SUPERSEDED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (state NOT IN ('ACCEPTED','REVOKED','SUPERSEDED') OR (consented_at IS NOT NULL AND decided_at IS NOT NULL AND holder_id IS NOT NULL)));
CREATE UNIQUE INDEX passport_components_live ON passport_components (report_id) WHERE state IN ('PROPOSED','ACCEPTED');
CREATE UNIQUE INDEX passport_components_series ON passport_components (series_id) WHERE state='ACCEPTED';
CREATE INDEX passport_components_property ON passport_components (source,property_ref,id);
CREATE INDEX passport_components_mandate ON passport_components (mandate_id,id);
CREATE INDEX passport_components_workspace ON passport_components (workspace_id,id DESC);
CREATE TRIGGER passport_components_guard BEFORE UPDATE OR DELETE ON passport_components FOR EACH ROW EXECUTE FUNCTION domain_state_guard('PROPOSED>ACCEPTED,PROPOSED>REJECTED,PROPOSED>WITHDRAWN,ACCEPTED>REVOKED,ACCEPTED>SUPERSEDED,ACCEPTED>WITHDRAWN');

-- +goose Down
-- +goose StatementBegin
DO $guard$ BEGIN
    IF EXISTS (SELECT FROM passport_components) THEN RAISE EXCEPTION 'property passports rely on these components; use verified recovery'; END IF;
END $guard$;
-- +goose StatementEnd
DROP TABLE passport_components;
