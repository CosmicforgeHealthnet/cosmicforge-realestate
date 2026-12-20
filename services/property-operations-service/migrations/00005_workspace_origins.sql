-- +goose Up
ALTER TABLE property_operations.legal_parties ADD COLUMN verification_expires_at timestamptz;
ALTER TABLE property_operations.memberships
    ADD COLUMN source_origin text CHECK (source_origin IN ('OWNER','BUSINESS')),
    ADD COLUMN source_account_id uuid,
    ADD COLUMN source_organisation_id uuid,
    ADD COLUMN source_membership_id uuid,
    ADD CONSTRAINT po_membership_source CHECK (
        (source_origin IS NULL AND source_account_id IS NULL AND source_organisation_id IS NULL AND source_membership_id IS NULL)
        OR (source_origin='OWNER' AND source_account_id IS NOT NULL AND source_organisation_id IS NULL AND source_membership_id IS NULL)
        OR (source_origin='BUSINESS' AND source_account_id IS NOT NULL AND source_organisation_id IS NOT NULL AND source_membership_id IS NOT NULL)
    ),
    ADD FOREIGN KEY (source_origin,source_account_id) REFERENCES property_operations.account_origins(origin,source_account_id);

-- +goose StatementBegin
CREATE FUNCTION property_operations.live_workspace_source(
    source text, actor_id uuid, org_id uuid, membership_id uuid, role_name text, verification_id uuid
) RETURNS boolean LANGUAGE plpgsql STABLE SET search_path=pg_catalog AS $fn$
BEGIN
    IF source='OWNER' AND to_regclass('po_owner.verification_links') IS NOT NULL THEN
        RETURN EXISTS (
            SELECT FROM po_owner.verification_links v
            JOIN po_owner.owner_accounts a ON a.account_id=v.account_id
            WHERE v.verification_id=live_workspace_source.verification_id AND v.verification_type='IDENTITY'
                AND v.subject_type='USER' AND v.subject_id=actor_id AND a.account_id=actor_id
                AND a.status='ACTIVE' AND v.status='VERIFIED' AND v.decided_at IS NOT NULL
                AND (v.expires_at IS NULL OR v.expires_at>statement_timestamp())
        );
    ELSIF source='BUSINESS' AND to_regclass('po_business.staff_memberships') IS NOT NULL THEN
        RETURN EXISTS (
            SELECT FROM po_business.staff_memberships m
            JOIN po_business.organisations o ON o.id=m.organisation_id
            JOIN po_business.business_accounts a ON a.id=m.account_id
            JOIN po_business.role_templates r ON r.id=m.role_id AND r.organisation_id=o.id
            JOIN po_business.verification_links v ON v.organisation_id=o.id AND v.purpose='KYB'
            WHERE o.id=org_id AND m.id=membership_id AND v.case_id=verification_id AND a.id=actor_id
                AND a.status='ACTIVE' AND m.status='ACTIVE' AND o.state='ACTIVE' AND r.active
                AND m.effective_at<=statement_timestamp() AND (m.expires_at IS NULL OR m.expires_at>statement_timestamp())
                AND v.provider_status='VERIFIED' AND (v.expires_at IS NULL OR v.expires_at>statement_timestamp())
                AND (role_name='STAFF' OR (role_name='REPRESENTATIVE' AND o.representative_account_id=a.id))
        );
    END IF;
    RETURN false;
END
$fn$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $guard$
BEGIN
    IF EXISTS (SELECT FROM property_operations.memberships WHERE source_origin IS NOT NULL) THEN
        RAISE EXCEPTION 'retain authoritative origin workspace memberships';
    END IF;
END
$guard$;
-- +goose StatementEnd
DROP FUNCTION property_operations.live_workspace_source(text,uuid,uuid,uuid,text,uuid);
ALTER TABLE property_operations.memberships
    DROP CONSTRAINT po_membership_source,
    DROP COLUMN source_origin,DROP COLUMN source_account_id,DROP COLUMN source_organisation_id,DROP COLUMN source_membership_id;
ALTER TABLE property_operations.legal_parties DROP COLUMN verification_expires_at;
