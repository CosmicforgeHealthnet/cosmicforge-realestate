-- +goose Up
-- What stands between a property and the public, and one reading of every
-- record that names a Marketplace customer. The origins keep the records;
-- nothing here copies them.

-- One legal review of one property. Clearance is the opinion of the
-- platform's reviewer on the evidence listed in checks. It is not a registry
-- search and proves no title.
CREATE TABLE property_operations.legal_reviews (
    id uuid PRIMARY KEY,
    source_domain text NOT NULL CHECK (source_domain IN ('individual-owner','business-operations')),
    property_id uuid NOT NULL,
    holder_id uuid NOT NULL,
    holder_org uuid,
    state text NOT NULL CHECK (state IN ('REQUESTED','INFORMATION_NEEDED','CLEARED','REFUSED','REVOKED','REPLACED')),
    intended_use text NOT NULL CHECK (intended_use IN ('RENT','SALE','SHORT_LET','LEASE','OFF_PLAN')),
    evidence uuid[] NOT NULL DEFAULT '{}' CHECK (cardinality(evidence) <= 20),
    note text NOT NULL DEFAULT '' CHECK (length(note) <= 2000),
    signals jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(signals)='array'),
    checks jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(checks)='array'),
    limitations text NOT NULL DEFAULT '' CHECK (length(limitations) <= 2000),
    reason text NOT NULL DEFAULT '' CHECK (length(reason) <= 1000),
    decided_by uuid,
    decided_at timestamptz,
    valid_until timestamptz,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CHECK (state NOT IN ('CLEARED','REFUSED','REVOKED') OR (decided_by IS NOT NULL AND decided_at IS NOT NULL)),
    CHECK (state<>'CLEARED' OR (valid_until > decided_at AND jsonb_array_length(checks) > 0))
);
CREATE UNIQUE INDEX legal_reviews_open ON property_operations.legal_reviews(source_domain,property_id) WHERE state IN ('REQUESTED','INFORMATION_NEEDED');
CREATE UNIQUE INDEX legal_reviews_cleared ON property_operations.legal_reviews(source_domain,property_id) WHERE state='CLEARED';
CREATE INDEX legal_reviews_queue ON property_operations.legal_reviews(state,created_at,id);
CREATE INDEX legal_reviews_property ON property_operations.legal_reviews(source_domain,property_id,created_at DESC);

CREATE TABLE property_operations.legal_review_events (
    id uuid PRIMARY KEY,
    review_id uuid NOT NULL REFERENCES property_operations.legal_reviews(id),
    action text NOT NULL,
    from_state text NOT NULL,
    to_state text NOT NULL,
    actor_domain text NOT NULL,
    actor_id uuid NOT NULL,
    reason text NOT NULL,
    detail jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL
);
CREATE INDEX legal_review_events_review ON property_operations.legal_review_events(review_id,id);
CREATE TRIGGER legal_review_events_fixed BEFORE UPDATE OR DELETE ON property_operations.legal_review_events FOR EACH ROW EXECUTE FUNCTION property_operations.passport_fixed();

-- The deployment's own rule: does every publication need a clearance? The
-- service writes it when it starts. Company market offers always need one.
CREATE TABLE property_operations.publication_rules (
    only_row boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    legal_review_required boolean NOT NULL,
    applies_to_live_from timestamptz NOT NULL,
    updated_at timestamptz NOT NULL
);

-- A doubt about a property: a customer's report, a match between registries
-- or a finding of the platform. Only a person holds a publication; the
-- holder may answer and appeal, and never learns who reported.
CREATE TABLE property_operations.risk_cases (
    id uuid PRIMARY KEY,
    source_domain text NOT NULL CHECK (source_domain IN ('individual-owner','business-operations')),
    property_id uuid NOT NULL,
    listing_id uuid,
    category text NOT NULL CHECK (category IN ('FALSE_OWNERSHIP','DUPLICATE_PROPERTY','BOUNDARY_OVERLAP','FORGED_DOCUMENT','NOT_AVAILABLE','MISLEADING_CONTENT','PRICE_BAIT','PAYMENT_DIVERSION','IMPERSONATION','SAFETY','OTHER')),
    state text NOT NULL CHECK (state IN ('OPEN','HELD','ANSWERED','APPEALED','CLEARED','CONFIRMED')),
    held boolean NOT NULL DEFAULT false,
    opened_by text NOT NULL CHECK (opened_by IN ('CUSTOMER','SYSTEM','ADMIN')),
    reporter_id uuid,
    statement text NOT NULL CHECK (length(statement) BETWEEN 5 AND 2000),
    evidence uuid[] NOT NULL DEFAULT '{}' CHECK (cardinality(evidence) <= 20),
    detail jsonb NOT NULL DEFAULT '{}',
    notice text NOT NULL DEFAULT '' CHECK (length(notice) <= 1000),
    answer text NOT NULL DEFAULT '' CHECK (length(answer) <= 2000),
    answer_evidence uuid[] NOT NULL DEFAULT '{}' CHECK (cardinality(answer_evidence) <= 20),
    decided_by uuid,
    appeal_of uuid,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CHECK ((opened_by='CUSTOMER') = (reporter_id IS NOT NULL)),
    CHECK (NOT held OR state IN ('HELD','ANSWERED','APPEALED','CONFIRMED')),
    CHECK (state NOT IN ('HELD','CLEARED','CONFIRMED') OR decided_by IS NOT NULL)
);
CREATE UNIQUE INDEX risk_cases_one_report ON property_operations.risk_cases(source_domain,property_id,reporter_id,category) WHERE reporter_id IS NOT NULL AND state NOT IN ('CLEARED','CONFIRMED');
CREATE UNIQUE INDEX risk_cases_one_finding ON property_operations.risk_cases(source_domain,property_id,category) WHERE opened_by='SYSTEM' AND state NOT IN ('CLEARED','CONFIRMED');
CREATE INDEX risk_cases_queue ON property_operations.risk_cases(state,created_at,id);
CREATE INDEX risk_cases_property ON property_operations.risk_cases(source_domain,property_id) WHERE held;
CREATE INDEX risk_cases_reporter ON property_operations.risk_cases(reporter_id,created_at DESC) WHERE reporter_id IS NOT NULL;
CREATE TABLE property_operations.risk_case_events (
    id uuid PRIMARY KEY,
    case_id uuid NOT NULL REFERENCES property_operations.risk_cases(id),
    action text NOT NULL,
    from_state text NOT NULL,
    to_state text NOT NULL,
    actor_domain text NOT NULL,
    actor_id uuid NOT NULL,
    reason text NOT NULL,
    created_at timestamptz NOT NULL
);
CREATE INDEX risk_case_events_case ON property_operations.risk_case_events(case_id,id);
CREATE TRIGGER risk_case_events_fixed BEFORE UPDATE OR DELETE ON property_operations.risk_case_events FOR EACH ROW EXECUTE FUNCTION property_operations.passport_fixed();

ALTER FUNCTION property_operations.passport_gate(text,uuid,text,boolean,timestamptz) RENAME TO passport_policy_gate;
-- +goose StatementBegin
CREATE FUNCTION property_operations.passport_gate(source text, property uuid, listing_category text, live boolean, at timestamptz)
RETURNS TABLE(policy_id uuid, problems jsonb) LANGUAGE sql STABLE SET search_path=pg_catalog AS $fn$
SELECT g.policy_id, legal.problems || coalesce(g.problems,'[]')
FROM (SELECT CASE WHEN EXISTS (SELECT FROM property_operations.publication_rules r WHERE r.legal_review_required AND (NOT live OR r.applies_to_live_from<=at))
          AND NOT EXISTS (SELECT FROM property_operations.legal_reviews l WHERE l.source_domain=source AND l.property_id=property AND l.state='CLEARED' AND l.valid_until>at)
        THEN '["PROOF_MISSING:LEGAL_REVIEW"]'::jsonb ELSE '[]'::jsonb END
      || CASE WHEN EXISTS (SELECT FROM property_operations.risk_cases k WHERE k.source_domain=source AND k.property_id=property AND k.held)
        THEN '["PROOF_BLOCKING:RISK_CASE"]'::jsonb ELSE '[]'::jsonb END AS problems) legal
LEFT JOIN property_operations.passport_policy_gate(source,property,listing_category,live,at) g ON true
WHERE g.policy_id IS NOT NULL OR jsonb_array_length(legal.problems)>0
$fn$;
-- +goose StatementEnd

-- Findings that a reviewer must look at. They compare what the registries
-- hold; a match is a question for a person, never a verdict.
-- +goose StatementBegin
CREATE FUNCTION property_operations.property_signals(source text, property uuid)
RETURNS TABLE(code text, other_source text, other_property uuid) LANGUAGE plpgsql STABLE SET search_path=pg_catalog AS $fn$
DECLARE refs text[]; prints text[];
BEGIN
    IF to_regclass('po_owner.land_parcels') IS NULL OR to_regclass('po_business.market_offers') IS NULL THEN
        RETURN;
    END IF;
    refs := ARRAY(SELECT upper(regexp_replace(l.parcel_ref,'[^A-Za-z0-9]','','g')) FROM po_owner.land_parcels l WHERE source='individual-owner' AND l.property_id=property AND l.status='ACTIVE'
        UNION SELECT upper(regexp_replace(n.attributes->>k,'[^A-Za-z0-9]','','g')) FROM po_business.inventory_nodes n, unnest(ARRAY['parcel_reference','title_reference']) k WHERE source='business-operations' AND n.id=property AND n.attributes ? k);
    prints := ARRAY(SELECT a.fingerprint FROM po_owner.property_addresses a WHERE source='individual-owner' AND a.property_id=property AND a.fingerprint<>'');
    RETURN QUERY SELECT 'SAME_PARCEL'::text,'individual-owner'::text,l.property_id FROM po_owner.land_parcels l
        WHERE l.status='ACTIVE' AND upper(regexp_replace(l.parcel_ref,'[^A-Za-z0-9]','','g'))=ANY(refs) AND NOT (source='individual-owner' AND l.property_id=property);
    RETURN QUERY SELECT DISTINCT 'SAME_PARCEL'::text,'business-operations'::text,n.id FROM po_business.inventory_nodes n, unnest(ARRAY['parcel_reference','title_reference']) k
        WHERE n.state IN ('DRAFT','ACTIVE','INACTIVE') AND upper(regexp_replace(n.attributes->>k,'[^A-Za-z0-9]','','g'))=ANY(refs) AND NOT (source='business-operations' AND n.id=property);
    RETURN QUERY SELECT 'SAME_ADDRESS'::text,'individual-owner'::text,a.property_id FROM po_owner.property_addresses a JOIN po_owner.properties p ON p.id=a.property_id
        WHERE a.fingerprint=ANY(prints) AND p.status<>'ARCHIVED' AND a.property_id<>property;
    RETURN QUERY SELECT 'OWNERSHIP_CONFLICT'::text,'individual-owner'::text,o.property_id FROM po_owner.ownership_records o WHERE source='individual-owner' AND o.property_id=property AND o.status='CONFLICT';
    RETURN QUERY SELECT 'OPEN_DISPUTE'::text,'individual-owner'::text,d.property_id FROM po_owner.domain_disputes d
        WHERE source='individual-owner' AND d.property_id=property AND d.category IN ('FORGED_DOCUMENT','FALSE_OWNERSHIP','DUPLICATE_PROPERTY') AND d.status IN ('OPEN','UNDER_REVIEW','AWAITING_INFORMATION') LIMIT 1;
END $fn$;
-- +goose StatementEnd

-- Every record of both origins that names this Marketplace customer, in one
-- shape. Drafts, staff notes, evidence, access codes and other customers
-- never leave it. next_actions is what the origin will accept from the
-- customer now; the origin checks again when the action arrives.
-- +goose StatementBegin
CREATE FUNCTION property_operations.customer_records(customer uuid)
RETURNS TABLE(source_domain text, kind text, id uuid, parent_kind text, parent_id uuid, listing_id uuid, property_id uuid, unit_id uuid, organisation_id uuid,
    state text, title text, starts_at timestamptz, ends_at timestamptz, respond_by timestamptz, amount_minor bigint, currency text, next_actions text[], version bigint, created_at timestamptz, updated_at timestamptz)
LANGUAGE plpgsql STABLE SET search_path=pg_catalog AS $fn$
DECLARE o text := 'individual-owner'; b text := 'business-operations'; none uuid; never timestamptz;
BEGIN
    IF to_regclass('po_owner.inquiries') IS NOT NULL THEN
        RETURN QUERY SELECT o,'inquiry'::text,x.id,''::text,none,x.listing_id,x.property_id,none,none,x.status,l.title,x.intended_move_in::timestamptz,never,never,NULL::bigint,NULL::text,'{}'::text[],x.version::bigint,x.created_at,x.updated_at
            FROM po_owner.inquiries x LEFT JOIN po_owner.listings l ON l.id=x.listing_id WHERE x.customer_ref_id=customer;
        RETURN QUERY SELECT o,'viewing'::text,x.id,CASE WHEN x.inquiry_id IS NULL THEN '' ELSE 'inquiry' END,x.inquiry_id,x.listing_id,x.property_id,none,none,x.status,l.title,coalesce(x.proposed_starts_at,x.starts_at),coalesce(x.proposed_ends_at,x.ends_at),never,NULL::bigint,NULL::text,
            CASE WHEN x.status='RESCHEDULED' THEN '{ACCEPT_RESCHEDULE,CANCEL}' WHEN x.status='CONFIRMED' THEN '{CANCEL,GET_ACCESS}' WHEN x.status='REQUESTED' THEN '{CANCEL}' ELSE '{}' END::text[],x.version::bigint,x.created_at,x.updated_at
            FROM po_owner.viewing_requests x LEFT JOIN po_owner.listings l ON l.id=x.listing_id WHERE x.customer_ref_id=customer;
        RETURN QUERY SELECT o,'application'::text,x.id,CASE WHEN x.inquiry_id IS NULL THEN '' ELSE 'inquiry' END,x.inquiry_id,x.listing_id,x.property_id,x.unit_id,none,x.status,l.title,x.desired_move_in::timestamptz,never,CASE WHEN x.status='INFO_REQUESTED' THEN x.respond_by ELSE x.expires_at END,NULL::bigint,NULL::text,
            CASE WHEN x.customer_ref_id<>customer THEN '{}' WHEN x.status IN ('RECEIVED','SUBMITTED','UNDER_REVIEW','INFO_REQUESTED','WAITLISTED','CONDITIONAL') THEN '{PROVIDE_EVIDENCE,WITHDRAW}' WHEN x.status='APPROVED' THEN '{WITHDRAW}' WHEN x.status='DECLINED' THEN '{APPEAL}' ELSE '{}' END::text[],x.version::bigint,x.created_at,x.updated_at
            FROM po_owner.rental_applications x LEFT JOIN po_owner.listings l ON l.id=x.listing_id WHERE x.id IN (SELECT y.id FROM po_owner.rental_applications y WHERE y.customer_ref_id=customer UNION SELECT p.application_id FROM po_owner.application_participants p WHERE p.customer_ref_id=customer);
        RETURN QUERY SELECT o,'offer'::text,x.id,'application'::text,x.application_id,x.listing_id,x.property_id,x.unit_id,none,x.status,l.title,x.start_date::timestamptz,(x.start_date+make_interval(months=>x.term_months::int))::timestamptz,x.expires_at,(x.cost_snapshot->>'first_payment_minor')::bigint,x.cost_snapshot->>'currency',
            CASE WHEN x.status='SENT' THEN '{ACCEPT,DECLINE}' ELSE '{}' END::text[],x.version::bigint,x.created_at,x.updated_at
            FROM po_owner.rental_offers x LEFT JOIN po_owner.listings l ON l.id=x.listing_id WHERE x.customer_ref_id=customer AND x.status<>'DRAFT';
        RETURN QUERY SELECT o,'agreement'::text,x.id,CASE WHEN x.offer_id IS NOT NULL THEN 'offer' WHEN x.loi_id IS NOT NULL THEN 'loi' WHEN x.renewal_case_id IS NOT NULL THEN 'renewal' ELSE '' END,coalesce(x.offer_id,x.loi_id,x.renewal_case_id),x.listing_id,x.property_id,x.unit_id,none,x.status,l.title,x.effective_at,never,never,NULL::bigint,NULL::text,
            CASE WHEN x.status='REVIEW' THEN '{APPROVE_REVIEW,REQUEST_CHANGES}' WHEN x.status='SIGNING' THEN '{CONFIRM_SIGNATURE,DECLINE_SIGNATURE}' ELSE '{}' END::text[],x.version::bigint,x.created_at,x.updated_at
            FROM po_owner.agreements x LEFT JOIN po_owner.listings l ON l.id=x.listing_id WHERE x.status<>'DRAFT' AND x.id IN (SELECT y.id FROM po_owner.agreements y WHERE y.customer_ref_id=customer UNION SELECT p.agreement_id FROM po_owner.agreement_participants p WHERE p.party_domain='marketplace' AND p.party_ref_id=customer AND p.removed_at IS NULL);
        RETURN QUERY SELECT o,'tenancy'::text,x.id,'agreement'::text,x.agreement_id,x.listing_id,x.property_id,x.unit_id,none,x.status,p.title,x.start_date::timestamptz,x.end_date::timestamptz,never,x.rent_minor::bigint,x.currency::text,
            CASE WHEN x.customer_ref_id<>customer THEN '{}' WHEN x.status IN ('ACTIVE','RENEWAL_PENDING') THEN '{GIVE_NOTICE,SUBMIT_METER_READING,REPORT_PROBLEM}' WHEN x.status<>'ENDED' THEN '{REPORT_PROBLEM}' ELSE '{}' END::text[],x.version::bigint,x.created_at,x.updated_at
            FROM po_owner.tenancies x JOIN po_owner.properties p ON p.id=x.property_id WHERE x.id IN (SELECT y.id FROM po_owner.tenancies y WHERE y.customer_ref_id=customer UNION SELECT y.id FROM po_owner.agreement_participants a JOIN po_owner.tenancies y ON y.agreement_id=a.agreement_id WHERE a.party_domain='marketplace' AND a.party_ref_id=customer AND a.role IN ('TENANT','CO_TENANT') AND a.removed_at IS NULL);
        RETURN QUERY SELECT o,'deposit'::text,x.id,'tenancy'::text,x.tenancy_id,t.listing_id,x.property_id,t.unit_id,none,x.status,p.title,never,never,x.response_due_at,x.amount_minor::bigint,x.currency::text,
            CASE WHEN x.status='DEDUCTION_PROPOSED' THEN '{ACCEPT,DISPUTE}' ELSE '{}' END::text[],x.version::bigint,x.created_at,x.updated_at
            FROM po_owner.deposit_obligations x JOIN po_owner.tenancies t ON t.id=x.tenancy_id JOIN po_owner.properties p ON p.id=x.property_id WHERE t.customer_ref_id=customer;
        RETURN QUERY SELECT o,'renewal'::text,x.id,'tenancy'::text,x.tenancy_id,t.listing_id,x.property_id,t.unit_id,none,x.status,p.title,r.start_date::timestamptz,(r.start_date+make_interval(months=>r.term_months::int))::timestamptz,x.respond_by,r.rent_minor::bigint,r.currency::text,
            CASE WHEN x.status IN ('PROPOSED','COUNTERED') AND r.proposed_by='OWNER' THEN '{ACCEPT,COUNTER,DECLINE}' WHEN x.status='COUNTERED' THEN '{WITHDRAW}' ELSE '{}' END::text[],x.version::bigint,x.created_at,x.updated_at
            FROM po_owner.renewal_cases x JOIN po_owner.tenancies t ON t.id=x.tenancy_id JOIN po_owner.properties p ON p.id=x.property_id LEFT JOIN po_owner.renewal_terms r ON r.case_id=x.id AND r.round_no=x.current_round WHERE t.customer_ref_id=customer;
        RETURN QUERY SELECT o,'notice'::text,x.id,'tenancy'::text,x.tenancy_id,t.listing_id,x.property_id,t.unit_id,none,x.status,x.notice_type,x.issued_at,x.effective_date::timestamptz,never,NULL::bigint,NULL::text,
            CASE WHEN x.issued_by='TENANT' THEN '{}' WHEN x.status='ISSUED' THEN '{RECEIVED,ACKNOWLEDGE,DISPUTE}' WHEN x.status='DELIVERED' THEN '{ACKNOWLEDGE,DISPUTE}' ELSE '{}' END::text[],x.version::bigint,x.created_at,x.updated_at
            FROM po_owner.notices x JOIN po_owner.tenancies t ON t.id=x.tenancy_id WHERE t.customer_ref_id=customer AND x.status<>'DRAFT';
        RETURN QUERY SELECT o,CASE x.phase WHEN 'MOVE_IN' THEN 'move_in_checklist' ELSE 'move_out_checklist' END,x.id,'tenancy'::text,x.tenancy_id,t.listing_id,x.property_id,t.unit_id,none,x.status,p.title,x.submitted_at,never,never,NULL::bigint,NULL::text,
            CASE WHEN x.status='SUBMITTED' AND x.tenant_ack_at IS NULL THEN '{ACKNOWLEDGE,DISPUTE}' ELSE '{}' END::text[],x.version::bigint,x.created_at,x.updated_at
            FROM po_owner.move_in_checklists x JOIN po_owner.tenancies t ON t.id=x.tenancy_id JOIN po_owner.properties p ON p.id=x.property_id WHERE t.customer_ref_id=customer AND x.status<>'OPEN';
        RETURN QUERY SELECT o,'loi'::text,x.id,''::text,none,x.listing_id,x.property_id,x.unit_id,none,x.status,l.title,never,never,x.respond_by,NULL::bigint,NULL::text,
            CASE WHEN x.status='COUNTERED' THEN '{ACCEPT,COUNTER,DECLINE,WITHDRAW}' WHEN x.status='SUBMITTED' THEN '{WITHDRAW}' ELSE '{}' END::text[],x.version::bigint,x.created_at,x.updated_at
            FROM po_owner.commercial_lois x LEFT JOIN po_owner.listings l ON l.id=x.listing_id WHERE x.applicant_ref_id=customer;
        RETURN QUERY SELECT o,'purchase_offer'::text,x.id,'sale'::text,x.sale_id,s.listing_id,s.property_id,s.unit_id,none,x.status,l.title,never,never,x.expires_at,x.amount_minor::bigint,x.currency::text,
            CASE WHEN x.status='SUBMITTED' AND x.made_by='OWNER' THEN '{ACCEPT,DECLINE}' WHEN x.status='SUBMITTED' THEN '{WITHDRAW}' ELSE '{}' END::text[],x.version::bigint,x.created_at,x.updated_at
            FROM po_owner.sale_offers x JOIN po_owner.sale_transactions s ON s.id=x.sale_id LEFT JOIN po_owner.listings l ON l.id=s.listing_id WHERE x.buyer_ref_id=customer;
        RETURN QUERY SELECT o,'sale'::text,x.id,'purchase_offer'::text,x.accepted_offer_id,x.listing_id,x.property_id,x.unit_id,none,x.status,p.title,never,x.target_closing_date::timestamptz,never,x.agreed_price_minor::bigint,x.currency::text,
            CASE WHEN x.status IN ('OFFER_ACCEPTED','DUE_DILIGENCE','CONTRACTING','CONDITIONS_PENDING','CLOSING') THEN '{CONFIRM_MILESTONE,RAISE_CONDITION,DISPUTE,WITHDRAW}' ELSE '{}' END::text[],x.version::bigint,x.created_at,x.updated_at
            FROM po_owner.sale_transactions x JOIN po_owner.properties p ON p.id=x.property_id WHERE x.buyer_ref_id=customer;
        RETURN QUERY SELECT o,'shortlet'::text,x.id,''::text,none,x.listing_id,x.property_id,none,none,x.status,l.title,x.check_in::timestamptz,x.check_out::timestamptz,x.hold_expires_at,x.total_minor::bigint,x.currency::text,
            CASE WHEN x.status IN ('HOLD','PENDING_APPROVAL','PENDING_PAYMENT','CONFIRMED') THEN '{CANCEL,EXTEND}' WHEN x.status='CHECKED_IN' THEN '{EXTEND}' ELSE '{}' END::text[],x.version::bigint,x.created_at,x.updated_at
            FROM po_owner.shortlet_bookings x JOIN po_owner.listings l ON l.id=x.listing_id WHERE x.customer_ref_id=customer;
        RETURN QUERY SELECT o,'shortlet_extension'::text,x.id,'shortlet'::text,x.booking_id,x.listing_id,x.property_id,none,none,x.status,l.title,x.previous_check_out::timestamptz,x.new_check_out::timestamptz,x.respond_by,x.amount_minor::bigint,x.currency::text,
            CASE WHEN x.status='REQUESTED' AND x.awaiting='GUEST' THEN '{ACCEPT,DECLINE}' ELSE '{}' END::text[],x.version::bigint,x.created_at,x.updated_at
            FROM po_owner.shortlet_booking_extensions x JOIN po_owner.shortlet_bookings k ON k.id=x.booking_id JOIN po_owner.listings l ON l.id=x.listing_id WHERE k.customer_ref_id=customer;
        RETURN QUERY SELECT o,'damage_claim'::text,x.id,'shortlet'::text,x.booking_id,k.listing_id,x.property_id,none,none,x.status,l.title,never,never,x.respond_by,x.claimed_minor::bigint,x.currency::text,
            CASE WHEN x.status='OPEN' THEN '{ACCEPT,DISPUTE}' ELSE '{}' END::text[],x.version::bigint,x.created_at,x.updated_at
            FROM po_owner.damage_claims x JOIN po_owner.shortlet_bookings k ON k.id=x.booking_id JOIN po_owner.listings l ON l.id=k.listing_id WHERE k.customer_ref_id=customer;
    END IF;
    IF to_regproc('po_business.market_customer_records') IS NOT NULL THEN
        RETURN QUERY SELECT b,x.domain,x.id,''::text,x.parent_id,(x.market->>'offer_id')::uuid,x.scope_id,x.subject_id,x.organisation_id,x.state,x.title,x.starts_at,x.ends_at,never,x.amount_minor,x.currency,x.next_actions,x.version,x.created_at,x.updated_at
            FROM po_business.market_customer_records('marketplace-service:account:'||customer::text) x;
    END IF;
END $fn$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $guard$
BEGIN
    IF EXISTS (SELECT FROM property_operations.legal_reviews) OR EXISTS (SELECT FROM property_operations.risk_cases) THEN
        RAISE EXCEPTION 'retain legal reviews, risk cases and their decisions';
    END IF;
END
$guard$;
-- +goose StatementEnd
DROP FUNCTION property_operations.customer_records(uuid);
DROP FUNCTION property_operations.property_signals(text,uuid);
DROP FUNCTION property_operations.passport_gate(text,uuid,text,boolean,timestamptz);
ALTER FUNCTION property_operations.passport_policy_gate(text,uuid,text,boolean,timestamptz) RENAME TO passport_gate;
DROP TABLE property_operations.risk_case_events, property_operations.risk_cases, property_operations.publication_rules, property_operations.legal_review_events, property_operations.legal_reviews;
