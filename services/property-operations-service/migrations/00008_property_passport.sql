-- +goose Up
-- The property passport: which proof a publication needs, the accepted
-- professional components with their standing, and who else may look. The
-- records themselves stay with their sources. Without a policy nothing
-- changes for a listing, and no existing record becomes verified here.
CREATE TABLE property_operations.passport_policies (
    id uuid PRIMARY KEY,
    source_domain text NOT NULL CHECK (source_domain IN ('individual-owner','business-operations')),
    category text NOT NULL CHECK (category='*' OR category ~ '^[A-Z][A-Z0-9_]{1,39}$'),
    policy_version integer NOT NULL CHECK (policy_version > 0),
    requirements jsonb NOT NULL CHECK (jsonb_typeof(requirements)='array' AND jsonb_array_length(requirements) <= 20),
    effective_from timestamptz NOT NULL,
    applies_to_live_from timestamptz NOT NULL,
    reason text NOT NULL,
    decided_by uuid NOT NULL,
    decision_reference text NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (applies_to_live_from >= effective_from),
    UNIQUE (source_domain,category,policy_version)
);
CREATE TABLE property_operations.passport_components (
    id uuid PRIMARY KEY,
    source_domain text NOT NULL CHECK (source_domain IN ('individual-owner','business-operations')),
    property_id uuid NOT NULL,
    component_version bigint NOT NULL CHECK (component_version > 0),
    kind text NOT NULL,
    state text NOT NULL,
    standing text NOT NULL,
    visibility text NOT NULL CHECK (visibility IN ('OWNER','BUYER','PUBLIC')),
    entry jsonb NOT NULL,
    signed_at timestamptz,
    valid_until date,
    synced_at timestamptz NOT NULL
);
CREATE INDEX passport_components_property ON property_operations.passport_components(source_domain,property_id,kind);
CREATE TABLE property_operations.passport_syncs (
    source_domain text NOT NULL,
    property_id uuid NOT NULL,
    dirty boolean NOT NULL,
    synced_at timestamptz,
    PRIMARY KEY (source_domain,property_id)
);
CREATE INDEX passport_syncs_due ON property_operations.passport_syncs(dirty DESC,synced_at);
CREATE TABLE property_operations.passport_grants (
    id uuid PRIMARY KEY,
    source_domain text NOT NULL CHECK (source_domain IN ('individual-owner','business-operations')),
    property_id uuid NOT NULL,
    holder_id uuid NOT NULL,
    holder_org uuid,
    grantee_domain text NOT NULL CHECK (grantee_domain IN ('marketplace','professional-services','property-manager')),
    grantee_id uuid NOT NULL,
    purpose text NOT NULL,
    expires_at timestamptz NOT NULL,
    ended_at timestamptz,
    end_reason text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (expires_at > created_at AND expires_at <= created_at + interval '91 days'),
    CHECK ((ended_at IS NULL) = (end_reason=''))
);
CREATE INDEX passport_grants_property ON property_operations.passport_grants(source_domain,property_id,id DESC);
CREATE INDEX passport_grants_grantee ON property_operations.passport_grants(grantee_domain,grantee_id,id DESC) WHERE ended_at IS NULL;
CREATE TABLE property_operations.passport_reads (
    id uuid PRIMARY KEY,
    grant_id uuid NOT NULL REFERENCES property_operations.passport_grants(id),
    component_id uuid,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX passport_reads_grant ON property_operations.passport_reads(grant_id,id);
CREATE TABLE property_operations.passport_decisions (
    id uuid PRIMARY KEY,
    source_domain text NOT NULL,
    property_id uuid NOT NULL,
    listing_id uuid NOT NULL,
    category text NOT NULL,
    policy_id uuid REFERENCES property_operations.passport_policies(id),
    eligible boolean NOT NULL,
    problems jsonb NOT NULL,
    components jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX passport_decisions_listing ON property_operations.passport_decisions(listing_id,id DESC);
-- +goose StatementBegin
CREATE FUNCTION property_operations.passport_fixed() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    RAISE EXCEPTION '% is append-only', TG_TABLE_NAME USING ERRCODE='23514';
END $fn$;
-- +goose StatementEnd
CREATE TRIGGER passport_policies_fixed BEFORE UPDATE OR DELETE ON property_operations.passport_policies FOR EACH ROW EXECUTE FUNCTION property_operations.passport_fixed();
CREATE TRIGGER passport_reads_fixed BEFORE UPDATE OR DELETE ON property_operations.passport_reads FOR EACH ROW EXECUTE FUNCTION property_operations.passport_fixed();
CREATE TRIGGER passport_decisions_fixed BEFORE UPDATE OR DELETE ON property_operations.passport_decisions FOR EACH ROW EXECUTE FUNCTION property_operations.passport_fixed();

-- The one place that decides whether a property proves what the policy in
-- force asks. No row means no policy. A blocking finding is never hidden by
-- another good report, and a listing that is not public yet needs a recent
-- reading of the professional records.
-- +goose StatementBegin
CREATE FUNCTION property_operations.passport_gate(source text, property uuid, listing_category text, live boolean, at timestamptz)
RETURNS TABLE(policy_id uuid, problems jsonb) LANGUAGE sql STABLE SET search_path=pg_catalog AS $fn$
WITH policy AS (
    SELECT p.id,p.requirements FROM property_operations.passport_policies p
    WHERE p.source_domain=source AND p.category IN (listing_category,'*')
      AND (CASE WHEN live THEN p.applies_to_live_from ELSE p.effective_from END)<=at
    ORDER BY (p.category=listing_category) DESC,p.policy_version DESC LIMIT 1
), result AS (
    SELECT r.ord,r.item->>'code' AS code,
        coalesce(bool_or(c.standing='BLOCKING'),false) AS blocked,
        coalesce(bool_or(c.standing='CURRENT' AND (c.valid_until IS NULL OR c.valid_until>=(at AT TIME ZONE 'UTC')::date)
            AND ((r.item->>'max_age_days')::int=0 OR c.signed_at+make_interval(days=>(r.item->>'max_age_days')::int)>=at)),false) AS good,
        max(CASE WHEN c.standing='CURRENT' THEN 'EXPIRED' ELSE c.standing END) AS other
    FROM policy CROSS JOIN LATERAL jsonb_array_elements(policy.requirements) WITH ORDINALITY r(item,ord)
    LEFT JOIN property_operations.passport_components c ON c.source_domain=source AND c.property_id=property AND c.state='ACCEPTED' AND (r.item->'any_of') ? c.kind
    GROUP BY r.ord,r.item
)
SELECT policy.id,
    (SELECT coalesce(jsonb_agg(CASE WHEN x.blocked THEN 'PROOF_BLOCKING:' WHEN x.other IS NULL THEN 'PROOF_MISSING:' ELSE 'PROOF_'||x.other||':' END||x.code ORDER BY x.ord) FILTER (WHERE x.blocked OR NOT x.good),'[]') FROM result x)
    || CASE WHEN live OR EXISTS(SELECT FROM property_operations.passport_syncs s WHERE s.source_domain=source AND s.property_id=property AND NOT s.dirty AND s.synced_at>at-interval '2 hours')
        THEN '[]'::jsonb ELSE '["PROOF_UNCHECKED:PROFESSIONAL_RECORDS"]'::jsonb END
FROM policy WHERE jsonb_array_length(policy.requirements)>0
$fn$;
-- +goose StatementEnd

-- The property's own records, read where they are kept. Names, account
-- identifiers, amounts and exact places never leave this function; parcel
-- references and dates only reach the holder and a person let in.
-- +goose StatementBegin
CREATE FUNCTION property_operations.passport_sections(source text, property uuid, audience text)
RETURNS jsonb LANGUAGE plpgsql STABLE SET search_path=pg_catalog AS $fn$
DECLARE r jsonb; inside boolean := audience IN ('OWNER','BUYER');
BEGIN
    IF source='individual-owner' AND to_regclass('po_owner.ownership_records') IS NOT NULL THEN
        SELECT jsonb_build_object(
            'known', EXISTS(SELECT FROM po_owner.properties p WHERE p.id=property),
            'ownership_verified', EXISTS(SELECT FROM po_owner.ownership_records o WHERE o.property_id=property AND o.is_primary AND o.status='VERIFIED' AND (o.expires_at IS NULL OR o.expires_at>statement_timestamp())),
            'completed_maintenance', (SELECT count(*) FROM po_owner.maintenance_jobs j JOIN po_owner.maintenance_requests q ON q.id=j.request_id WHERE q.property_id=property AND j.status='ACCEPTED')) INTO r;
        IF inside THEN
            r := r || jsonb_build_object(
                'ownership', (SELECT coalesce(jsonb_agg(jsonb_build_object('id',o.id,'version',o.version,'claim_type',o.claim_type,'status',o.status,'primary',o.is_primary,'verified_at',o.verified_at,'expires_at',o.expires_at) ORDER BY o.id DESC),'[]') FROM po_owner.ownership_records o WHERE o.property_id=property AND o.status IN ('VERIFIED','TRANSFERRED','CONFLICT','REVERIFICATION_REQUIRED','TRANSFER_PENDING')),
                'transfers', (SELECT coalesce(jsonb_agg(jsonb_build_object('id',c.id,'version',c.version,'case_type',c.case_type,'completed_at',c.updated_at) ORDER BY c.id DESC),'[]') FROM po_owner.ownership_change_cases c WHERE c.property_id=property AND c.status='COMPLETED'),
                'parcels', (SELECT coalesce(jsonb_agg(jsonb_build_object('id',l.id,'version',l.version,'parcel_ref',l.parcel_ref,'title_type',l.title_type,'area_sqm',l.area_sqm,'zoning',l.zoning) ORDER BY l.id),'[]') FROM po_owner.land_parcels l WHERE l.property_id=property AND l.status='ACTIVE'),
                'maintenance', (SELECT coalesce(jsonb_agg(jsonb_build_object('id',x.id,'version',x.version,'category',x.category,'accepted_at',x.accepted_at)),'[]') FROM (SELECT j.id,j.version,q.category,j.accepted_at FROM po_owner.maintenance_jobs j JOIN po_owner.maintenance_requests q ON q.id=j.request_id WHERE q.property_id=property AND j.status='ACCEPTED' ORDER BY j.accepted_at DESC LIMIT 200) x),
                'equipment', (SELECT coalesce(jsonb_agg(jsonb_build_object('id',a.id,'version',a.version,'asset_type',a.asset_type,'name',a.name,'installed_on',a.installed_on,'warranty_until',a.warranty_until,'last_serviced_on',a.last_serviced_on) ORDER BY a.id),'[]') FROM po_owner.property_assets a WHERE a.property_id=property AND a.status='ACTIVE'),
                'insurance', (SELECT coalesce(jsonb_agg(jsonb_build_object('id',i.id,'version',i.version,'kind',i.product_type,'state',i.status,'ends_at',i.ends_on) ORDER BY i.id DESC),'[]') FROM po_owner.insurance_policies i WHERE i.property_id=property AND i.status<>'CANCELLED'),
                'construction', (SELECT coalesce(jsonb_agg(jsonb_build_object('id',g.id,'project_id',g.project_id,'scope',g.grant_data->>'scope','handover_digest',g.handover->'handover'->>'digest','handed_over_at',g.handover_at) ORDER BY g.id DESC),'[]') FROM po_owner.owner_project_authorizations g WHERE g.property_id=property AND g.handover IS NOT NULL));
        END IF;
    ELSIF source='business-operations' AND to_regclass('po_business.inventory_verification_links') IS NOT NULL THEN
        SELECT jsonb_build_object(
            'known', EXISTS(SELECT FROM po_business.inventory_nodes n WHERE n.id=property AND n.kind='PROPERTY'),
            'ownership_verified', EXISTS(SELECT FROM po_business.inventory_verification_links v JOIN po_business.inventory_nodes n ON n.id=v.node_id WHERE v.node_id=property AND v.provider_status='VERIFIED' AND v.node_version=n.version AND (v.expires_at IS NULL OR v.expires_at>statement_timestamp())),
            'completed_maintenance', (SELECT count(*) FROM po_business.work_orders w WHERE w.property_id=property AND w.state='VERIFIED')) INTO r;
        IF inside THEN
            r := r || jsonb_build_object(
                'ownership', (SELECT coalesce(jsonb_agg(jsonb_build_object('id',v.id,'version',v.version,'status',v.provider_status,'verified_at',v.provider_updated_at,'expires_at',v.expires_at)),'[]') FROM po_business.inventory_verification_links v WHERE v.node_id=property),
                'transfers', '[]'::jsonb, 'parcels', '[]'::jsonb,
                'maintenance', (SELECT coalesce(jsonb_agg(jsonb_build_object('id',x.id,'version',x.version,'category',x.kind,'accepted_at',x.updated_at)),'[]') FROM (SELECT w.id,w.version,w.kind,w.updated_at FROM po_business.work_orders w WHERE w.property_id=property AND w.state='VERIFIED' ORDER BY w.updated_at DESC LIMIT 200) x),
                'insurance', (SELECT coalesce(jsonb_agg(jsonb_build_object('id',i.id,'version',i.version,'kind',i.kind,'state',i.state,'ends_at',i.ends_at) ORDER BY i.id DESC),'[]') FROM po_business.insurance_policy_refs i WHERE i.property_id=property AND i.state<>'CANCELLED'),
                'construction', (SELECT coalesce(jsonb_agg(jsonb_build_object('id',g.id,'project_id',g.project_id,'scope',g.grant_data->>'scope','state',g.state) ORDER BY g.id DESC),'[]') FROM po_business.business_project_authorizations g WHERE g.property_id=property AND g.state='APPROVED'));
        END IF;
    END IF;
    RETURN coalesce(r, jsonb_build_object('known', false));
END $fn$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $guard$
BEGIN
    IF EXISTS (SELECT FROM property_operations.passport_policies) OR EXISTS (SELECT FROM property_operations.passport_grants) OR EXISTS (SELECT FROM property_operations.passport_decisions) THEN
        RAISE EXCEPTION 'retain passport policies, grants and publication decisions';
    END IF;
END
$guard$;
-- +goose StatementEnd
DROP FUNCTION property_operations.passport_sections(text,uuid,text);
DROP FUNCTION property_operations.passport_gate(text,uuid,text,boolean,timestamptz);
DROP TABLE property_operations.passport_decisions, property_operations.passport_reads, property_operations.passport_grants, property_operations.passport_syncs, property_operations.passport_components, property_operations.passport_policies;
DROP FUNCTION property_operations.passport_fixed();
