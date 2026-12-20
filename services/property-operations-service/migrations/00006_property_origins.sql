-- +goose Up
CREATE TABLE property_operations.property_grant_sources (
    property_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    origin text NOT NULL,
    source_property_id uuid NOT NULL,
    source_account_id uuid NOT NULL,
    source_organisation_id uuid,
    verification_id uuid NOT NULL,
    PRIMARY KEY (property_id,workspace_id),
    FOREIGN KEY (property_id,workspace_id) REFERENCES property_operations.property_workspace_grants(property_id,workspace_id),
    FOREIGN KEY (origin,source_property_id) REFERENCES property_operations.property_origins(origin,source_property_id),
    FOREIGN KEY (origin,source_account_id) REFERENCES property_operations.account_origins(origin,source_account_id),
    CHECK ((origin='BUSINESS')=(source_organisation_id IS NOT NULL))
);

-- +goose StatementBegin
CREATE FUNCTION property_operations.verified_property_source(
    source text, actor_id uuid, org_id uuid, legacy_property_id uuid
) RETURNS uuid LANGUAGE plpgsql STABLE SET search_path=pg_catalog AS $fn$
DECLARE proof uuid;
BEGIN
    IF source='OWNER' AND to_regclass('po_owner.ownership_records') IS NOT NULL THEN
        SELECT v.verification_id INTO proof FROM po_owner.properties p
        JOIN po_owner.ownership_records o ON o.property_id=p.id AND o.is_primary
        JOIN po_owner.verification_links v ON v.verification_id=o.verification_id
        WHERE p.id=legacy_property_id AND p.status='ACTIVE' AND p.owner_account_id=actor_id
          AND o.claimant_account_id=actor_id AND o.status='VERIFIED' AND o.verified_at IS NOT NULL
          AND (o.expires_at IS NULL OR o.expires_at>statement_timestamp())
          AND v.status='VERIFIED' AND v.verification_type='PROPERTY_AUTHORITY'
          AND v.subject_type='PROPERTY' AND v.subject_id=p.id AND v.account_id=actor_id
          AND v.property_id=p.id AND v.ownership_record_id=o.id
          AND (v.expires_at IS NULL OR v.expires_at>statement_timestamp());
    ELSIF source='BUSINESS' AND to_regclass('po_business.inventory_verification_links') IS NOT NULL THEN
        SELECT v.case_id INTO proof FROM po_business.inventory_nodes p
        JOIN po_business.organisations o ON o.id=p.organisation_id
        JOIN po_business.inventory_verification_links v ON v.node_id=p.id AND v.organisation_id=o.id
        WHERE o.id=org_id AND o.state='ACTIVE' AND o.representative_account_id=actor_id
          AND p.id=legacy_property_id AND p.kind='PROPERTY' AND p.state='ACTIVE'
          AND v.provider_status='VERIFIED' AND v.node_version=p.version
          AND (v.expires_at IS NULL OR v.expires_at>statement_timestamp());
    END IF;
    RETURN proof;
END
$fn$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $guard$
BEGIN
    IF EXISTS (SELECT FROM property_operations.property_grant_sources) THEN
        RAISE EXCEPTION 'retain verified origin property evidence';
    END IF;
END
$guard$;
-- +goose StatementEnd
DROP FUNCTION property_operations.verified_property_source(text,uuid,uuid,uuid);
DROP TABLE property_operations.property_grant_sources;
