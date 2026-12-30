-- +goose Up
-- A completed purchase of a Marketplace customer. It exists before the buyer
-- has an account here. Payment, closing, possession, the review of the title
-- and the official registration are different facts: the first, third and
-- last are read from the sale; only a person decides the review.
CREATE TABLE property_operations.acquisitions (
    id uuid PRIMARY KEY,
    source_domain text NOT NULL CHECK (source_domain IN ('individual-owner','business-operations')),
    sale_kind text NOT NULL CHECK (sale_kind IN ('sale','sale_transaction','land_transaction','development_allocation')),
    sale_id uuid NOT NULL,
    property_id uuid NOT NULL,
    unit_id uuid,
    seller_id uuid,
    seller_org uuid,
    buyer_id uuid NOT NULL,
    title text NOT NULL CHECK (length(title) BETWEEN 1 AND 300),
    place text NOT NULL DEFAULT '' CHECK (length(place) <= 300),
    amount_minor bigint,
    currency text,
    closed_at timestamptz NOT NULL,
    state text NOT NULL CHECK (state IN ('OPEN','HELD','ATTACHED','TRANSFERRED')),
    hold_reason text NOT NULL DEFAULT '' CHECK (length(hold_reason) <= 1000),
    title_state text NOT NULL DEFAULT 'PENDING' CHECK (title_state IN ('PENDING','UNDER_REVIEW','CLEARED','INSUFFICIENT','CONTESTED')),
    build_state text NOT NULL DEFAULT 'NOT_ASKED' CHECK (build_state IN ('NOT_ASKED','ASKED','CONFIRMED','REFUSED')),
    build_until timestamptz,
    review_statement text NOT NULL DEFAULT '' CHECK (length(review_statement) <= 2000),
    review_evidence uuid[] NOT NULL DEFAULT '{}' CHECK (cardinality(review_evidence) <= 20),
    review jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(review)='object'),
    reviewed_by uuid,
    reviewed_at timestamptz,
    held_origin text CHECK (held_origin IN ('OWNER','BUSINESS')),
    held_property uuid,
    released_at timestamptz,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    UNIQUE (source_domain,sale_id),
    CHECK ((source_domain='individual-owner') = (seller_id IS NOT NULL AND seller_org IS NULL)),
    CHECK ((source_domain='business-operations') = (seller_org IS NOT NULL)),
    CHECK ((held_origin IS NULL) = (held_property IS NULL)),
    CHECK (state<>'ATTACHED' OR (held_property IS NOT NULL AND released_at IS NOT NULL)),
    CHECK (title_state NOT IN ('CLEARED','INSUFFICIENT') OR reviewed_by IS NOT NULL),
    CHECK (build_state<>'CONFIRMED' OR (title_state='CLEARED' AND build_until IS NOT NULL AND reviewed_by IS NOT NULL))
);
CREATE INDEX acquisitions_buyer ON property_operations.acquisitions(buyer_id,updated_at);
CREATE INDEX acquisitions_property ON property_operations.acquisitions(source_domain,property_id) WHERE released_at IS NULL;
CREATE INDEX acquisitions_review ON property_operations.acquisitions(updated_at,id) WHERE title_state='UNDER_REVIEW' OR state='HELD';

-- Who bought. A person speaks for themselves; a company through the customer
-- who bought for it. customer_id is set once that person confirmed.
CREATE TABLE property_operations.acquisition_parties (
    id uuid PRIMARY KEY,
    acquisition_id uuid NOT NULL REFERENCES property_operations.acquisitions(id),
    kind text NOT NULL CHECK (kind IN ('PERSON','COMPANY')),
    customer_id uuid NOT NULL,
    name text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 200),
    registration_number text NOT NULL DEFAULT '' CHECK (length(registration_number) <= 80),
    share_bps integer NOT NULL CHECK (share_bps BETWEEN 1 AND 10000),
    state text NOT NULL CHECK (state IN ('INVITED','CONFIRMED','DECLINED','REMOVED')),
    evidence uuid[] NOT NULL DEFAULT '{}' CHECK (cardinality(evidence) <= 20),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CHECK ((kind='COMPANY') = (registration_number<>''))
);
CREATE UNIQUE INDEX acquisition_parties_one ON property_operations.acquisition_parties(acquisition_id,customer_id,kind,lower(registration_number)) WHERE state IN ('INVITED','CONFIRMED');
CREATE INDEX acquisition_parties_customer ON property_operations.acquisition_parties(customer_id) WHERE state IN ('INVITED','CONFIRMED');

-- What a buyer lets Property Operations show to their linked account there.
CREATE TABLE property_operations.acquisition_consents (
    id uuid PRIMARY KEY,
    party_id uuid NOT NULL REFERENCES property_operations.acquisition_parties(id),
    documents boolean NOT NULL,
    text_version text NOT NULL,
    expires_at timestamptz NOT NULL,
    ended_at timestamptz,
    created_at timestamptz NOT NULL,
    CHECK (expires_at > created_at)
);
CREATE UNIQUE INDEX acquisition_consents_live ON property_operations.acquisition_consents(party_id) WHERE ended_at IS NULL;

CREATE TABLE property_operations.property_claims (
    id uuid PRIMARY KEY,
    acquisition_id uuid NOT NULL REFERENCES property_operations.acquisitions(id),
    party_id uuid NOT NULL REFERENCES property_operations.acquisition_parties(id),
    consent_id uuid NOT NULL REFERENCES property_operations.acquisition_consents(id),
    account_id uuid NOT NULL REFERENCES property_operations.accounts(id),
    link_id uuid NOT NULL,
    workspace_id uuid NOT NULL REFERENCES property_operations.workspaces(id),
    origin text NOT NULL CHECK (origin IN ('OWNER','BUSINESS')),
    source_account_id uuid NOT NULL,
    source_organisation_id uuid,
    state text NOT NULL CHECK (state IN ('REQUESTED','EVIDENCE_REQUIRED','UNDER_REVIEW','APPROVED','ATTACHED','CONFLICT','REJECTED','WITHDRAWN','EXPIRED','CONTESTED')),
    missing text[] NOT NULL DEFAULT '{}',
    statement text NOT NULL DEFAULT '' CHECK (length(statement) <= 2000),
    evidence uuid[] NOT NULL DEFAULT '{}' CHECK (cardinality(evidence) <= 20),
    contested_by text CHECK (contested_by IN ('CLAIMANT','HOLDER')),
    contest text NOT NULL DEFAULT '' CHECK (length(contest) <= 2000),
    contest_evidence uuid[] NOT NULL DEFAULT '{}' CHECK (cardinality(contest_evidence) <= 20),
    reason_code text NOT NULL DEFAULT '',
    decision_reason text NOT NULL DEFAULT '' CHECK (length(decision_reason) <= 2000),
    decided_by uuid,
    decided_at timestamptz,
    attached_property uuid,
    attached_at timestamptz,
    expires_at timestamptz NOT NULL,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CHECK ((origin='BUSINESS') = (source_organisation_id IS NOT NULL)),
    CHECK ((state='ATTACHED') = (attached_property IS NOT NULL AND attached_at IS NOT NULL)),
    CHECK (state NOT IN ('APPROVED','ATTACHED','REJECTED') OR decided_by IS NOT NULL)
);
-- One interest is attached at most once, and claimed once at a time.
CREATE UNIQUE INDEX property_claims_one ON property_operations.property_claims(party_id) WHERE state NOT IN ('REJECTED','WITHDRAWN','EXPIRED');
CREATE INDEX property_claims_account ON property_operations.property_claims(account_id,id);
CREATE INDEX property_claims_queue ON property_operations.property_claims(state,id);
CREATE INDEX property_claims_acquisition ON property_operations.property_claims(acquisition_id);
CREATE INDEX property_claims_due ON property_operations.property_claims(expires_at) WHERE state IN ('REQUESTED','EVIDENCE_REQUIRED');

-- Everything that happened to a purchase and its claims. Public steps are
-- shown to the parties; the rest only to staff.
CREATE TABLE property_operations.acquisition_events (
    id uuid PRIMARY KEY,
    acquisition_id uuid NOT NULL REFERENCES property_operations.acquisitions(id),
    claim_id uuid REFERENCES property_operations.property_claims(id),
    party_id uuid REFERENCES property_operations.acquisition_parties(id),
    action text NOT NULL,
    from_state text NOT NULL,
    to_state text NOT NULL,
    actor_domain text NOT NULL,
    actor_id uuid,
    summary text NOT NULL DEFAULT '' CHECK (length(summary) <= 1000),
    staff_only boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL
);
CREATE INDEX acquisition_events_of ON property_operations.acquisition_events(acquisition_id,id);
CREATE TRIGGER acquisition_events_fixed BEFORE UPDATE OR DELETE ON property_operations.acquisition_events FOR EACH ROW EXECUTE FUNCTION property_operations.passport_fixed();

-- Messages to the person here. The state is what the message service said.
CREATE TABLE property_operations.claim_notices (
    id uuid PRIMARY KEY,
    claim_id uuid NOT NULL REFERENCES property_operations.property_claims(id),
    account_id uuid NOT NULL REFERENCES property_operations.accounts(id),
    summary text NOT NULL CHECK (length(summary) BETWEEN 1 AND 500),
    state text NOT NULL DEFAULT 'DUE' CHECK (state IN ('DUE','HANDED_OVER','REFUSED','NO_ADDRESS')),
    attempts integer NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL
);
CREATE INDEX claim_notices_due ON property_operations.claim_notices(next_attempt_at) WHERE state='DUE';

-- One place can have had several records: with an earlier holder, in the other
-- half of this application, or as part of a larger property. Equal numbers in
-- the two halves mean nothing; only this table connects them.
CREATE TABLE property_operations.property_lineage (
    id uuid PRIMARY KEY,
    from_origin text NOT NULL CHECK (from_origin IN ('OWNER','BUSINESS')),
    from_property uuid NOT NULL,
    from_unit uuid,
    to_origin text NOT NULL CHECK (to_origin IN ('OWNER','BUSINESS')),
    to_property uuid NOT NULL,
    relation text NOT NULL CHECK (relation IN ('CONTINUES','SPLIT_FROM')),
    claim_id uuid REFERENCES property_operations.property_claims(id),
    effective_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL,
    CHECK ((relation='SPLIT_FROM') = (from_unit IS NOT NULL)),
    CHECK (from_origin<>to_origin OR from_property<>to_property)
);
CREATE UNIQUE INDEX property_lineage_one ON property_operations.property_lineage(from_origin,from_property,coalesce(from_unit,from_property));
CREATE UNIQUE INDEX property_lineage_to ON property_operations.property_lineage(to_origin,to_property);
CREATE TRIGGER property_lineage_fixed BEFORE UPDATE OR DELETE ON property_operations.property_lineage FOR EACH ROW EXECUTE FUNCTION property_operations.passport_fixed();

-- Completed sales of Marketplace customers in both halves.
-- +goose StatementBegin
CREATE FUNCTION property_operations.closed_sales()
RETURNS TABLE(source_domain text, sale_kind text, sale_id uuid, property_id uuid, unit_id uuid, seller_id uuid, seller_org uuid, buyer_id uuid, title text, place text, amount_minor bigint, currency text, closed_at timestamptz)
LANGUAGE plpgsql STABLE SET search_path=pg_catalog AS $fn$
BEGIN
    IF to_regclass('po_owner.sale_transactions') IS NOT NULL THEN
        RETURN QUERY SELECT 'individual-owner'::text,'sale'::text,s.id,s.property_id,s.unit_id,p.owner_account_id,NULL::uuid,s.buyer_ref_id,
            CASE WHEN u.id IS NULL THEN p.title ELSE left(u.label||', '||p.title,300) END,concat_ws(', ',a.area_label,a.city,a.state_region),s.agreed_price_minor::bigint,s.currency::text,s.completed_at
            FROM po_owner.sale_transactions s JOIN po_owner.properties p ON p.id=s.property_id LEFT JOIN po_owner.property_units u ON u.id=s.unit_id LEFT JOIN po_owner.property_addresses a ON a.property_id=p.id
            WHERE s.status='COMPLETED' AND s.buyer_ref_id IS NOT NULL AND s.completed_at IS NOT NULL;
    END IF;
    IF to_regclass('po_business.land_transactions') IS NOT NULL THEN
        RETURN QUERY SELECT 'business-operations'::text,x.kind,x.id,x.scope,nullif(x.subject,x.scope),NULL::uuid,x.org,split_part(x.ref,':',3)::uuid,
            CASE WHEN c.id IS NULL THEN n.name ELSE left(c.name||', '||n.name,300) END,concat_ws(', ',n.attributes->>'city'),x.amount,x.money,x.at
            FROM (
                SELECT 'sale_transaction'::text AS kind,s.id,s.scope_id AS scope,s.subject_id AS subject,s.organisation_id AS org,o.counterparty_reference AS ref,coalesce(o.amount_minor,s.amount_minor) AS amount,coalesce(o.currency,s.currency) AS money,coalesce(s.closed_at,s.updated_at) AS at
                    FROM po_business.sale_transactions s JOIN po_business.sale_offers o ON o.organisation_id=s.organisation_id AND o.parent_id=s.id AND o.state='ACCEPTED' WHERE s.state='COMPLETED'
                UNION ALL SELECT 'land_transaction',l.id,l.scope_id,l.subject_id,l.organisation_id,l.counterparty_reference,l.amount_minor,l.currency,coalesce(l.closed_at,l.updated_at) FROM po_business.land_transactions l WHERE l.state='COMPLETED' AND l.kind='SALE'
                UNION ALL SELECT 'development_allocation',d.id,d.scope_id,d.subject_id,d.organisation_id,d.counterparty_reference,d.amount_minor,d.currency,coalesce(d.closed_at,d.updated_at) FROM po_business.development_allocations d WHERE d.state='HANDED_OVER'
            ) x JOIN po_business.inventory_nodes n ON n.id=x.scope AND n.organisation_id=x.org LEFT JOIN po_business.inventory_nodes c ON c.id=x.subject AND c.id<>x.scope AND c.organisation_id=x.org
            WHERE x.ref ~ '^marketplace-service:account:[0-9a-f-]{36}$';
    END IF;
END $fn$;
-- +goose StatementEnd

-- What the sale itself says about money, keys and registration.
-- +goose StatementBegin
CREATE FUNCTION property_operations.sale_facts(source text, sale uuid)
RETURNS TABLE(payment text, possession text, registration text) LANGUAGE plpgsql STABLE SET search_path=pg_catalog AS $fn$
BEGIN
    IF source='individual-owner' AND to_regclass('po_owner.closing_milestones') IS NOT NULL THEN
        RETURN QUERY SELECT
            CASE WHEN count(*) FILTER (WHERE m.kind='PAYMENT')=0 THEN 'NOT_RECORDED' WHEN bool_and(m.status='SATISFIED') FILTER (WHERE m.kind='PAYMENT') THEN 'SETTLED' WHEN bool_or(m.status='SATISFIED') FILTER (WHERE m.kind='PAYMENT') THEN 'PART_PAID' ELSE 'OUTSTANDING' END,
            CASE WHEN count(*) FILTER (WHERE m.kind='HANDOVER')=0 THEN 'NOT_RECORDED' WHEN bool_and(m.status='SATISFIED') FILTER (WHERE m.kind='HANDOVER') THEN 'HANDED_OVER' ELSE 'PENDING' END,
            CASE WHEN count(*) FILTER (WHERE m.kind='PERFECTION')=0 THEN 'NOT_RECORDED' WHEN bool_and(m.status='SATISFIED') FILTER (WHERE m.kind='PERFECTION') THEN 'EVIDENCE_RECORDED' ELSE 'PENDING' END
            FROM po_owner.closing_milestones m WHERE m.sale_id=sale;
    ELSIF source='business-operations' AND to_regclass('po_business.closing_milestones') IS NOT NULL THEN
        RETURN QUERY SELECT
            CASE WHEN bool_or(m.kind='BALANCE_PAID' AND m.state='CONFIRMED') THEN 'SETTLED' WHEN bool_or(m.kind IN ('BALANCE_PAID','DEPOSIT_PAID') AND m.state='CONFIRMED') THEN 'PART_PAID' WHEN bool_or(m.kind IN ('BALANCE_PAID','DEPOSIT_PAID')) THEN 'OUTSTANDING' ELSE 'NOT_RECORDED' END,
            CASE WHEN EXISTS (SELECT FROM po_business.development_allocations d WHERE d.id=sale AND d.state='HANDED_OVER') OR bool_or(m.kind='KEYS_HANDED_OVER' AND m.state='CONFIRMED') THEN 'HANDED_OVER' WHEN bool_or(m.kind='KEYS_HANDED_OVER') THEN 'PENDING' ELSE 'NOT_RECORDED' END,
            CASE WHEN bool_or(m.kind='REGISTRATION_PERFECTED' AND m.state='CONFIRMED') THEN 'EVIDENCE_RECORDED' WHEN bool_or(m.kind='REGISTRATION_PERFECTED') THEN 'PENDING' ELSE 'NOT_RECORDED' END
            FROM po_business.closing_milestones m WHERE m.subject_id=sale OR m.parent_id=sale;
    ELSE
        RETURN QUERY SELECT 'NOT_RECORDED'::text,'NOT_RECORDED'::text,'NOT_RECORDED'::text;
    END IF;
END $fn$;
-- +goose StatementEnd

-- A sold place cannot be offered again by the seller, whoever has claimed it.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION property_operations.passport_gate(source text, property uuid, listing_category text, live boolean, at timestamptz)
RETURNS TABLE(policy_id uuid, problems jsonb) LANGUAGE sql STABLE SET search_path=pg_catalog AS $fn$
SELECT g.policy_id, legal.problems || coalesce(g.problems,'[]')
FROM (SELECT CASE WHEN EXISTS (SELECT FROM property_operations.publication_rules r WHERE r.legal_review_required AND (NOT live OR r.applies_to_live_from<=at))
          AND NOT EXISTS (SELECT FROM property_operations.legal_reviews l WHERE l.source_domain=source AND l.property_id=property AND l.state='CLEARED' AND l.valid_until>at)
        THEN '["PROOF_MISSING:LEGAL_REVIEW"]'::jsonb ELSE '[]'::jsonb END
      || CASE WHEN EXISTS (SELECT FROM property_operations.risk_cases k WHERE k.source_domain=source AND k.property_id=property AND k.held)
        THEN '["PROOF_BLOCKING:RISK_CASE"]'::jsonb ELSE '[]'::jsonb END
      || CASE WHEN EXISTS (SELECT FROM property_operations.acquisitions a WHERE a.source_domain=source AND a.property_id=property AND a.unit_id IS NULL AND a.released_at IS NULL)
        THEN '["PROOF_BLOCKING:SOLD"]'::jsonb ELSE '[]'::jsonb END AS problems) legal
LEFT JOIN property_operations.passport_policy_gate(source,property,listing_category,live,at) g ON true
WHERE g.policy_id IS NOT NULL OR jsonb_array_length(legal.problems)>0
$fn$;
-- +goose StatementEnd

ALTER FUNCTION property_operations.customer_records(uuid) RENAME TO origin_customer_records;
-- +goose StatementBegin
CREATE FUNCTION property_operations.customer_records(customer uuid)
RETURNS TABLE(source_domain text, kind text, id uuid, parent_kind text, parent_id uuid, listing_id uuid, property_id uuid, unit_id uuid, organisation_id uuid,
    state text, title text, starts_at timestamptz, ends_at timestamptz, respond_by timestamptz, amount_minor bigint, currency text, next_actions text[], version bigint, created_at timestamptz, updated_at timestamptz)
LANGUAGE sql STABLE SET search_path=pg_catalog AS $fn$
SELECT * FROM property_operations.origin_customer_records(customer)
UNION ALL SELECT a.source_domain,'acquisition',a.id,a.sale_kind,a.sale_id,NULL,a.property_id,a.unit_id,a.seller_org,
    CASE WHEN m.invited THEN 'INVITED' WHEN a.state='OPEN' AND a.title_state='UNDER_REVIEW' THEN 'UNDER_REVIEW' WHEN a.state='OPEN' AND a.title_state='CLEARED' THEN 'TITLE_CLEARED' WHEN a.state='OPEN' AND a.title_state IN ('INSUFFICIENT','CONTESTED') THEN 'TITLE_'||a.title_state ELSE a.state END,
    a.title,a.closed_at,NULL,NULL,CASE WHEN a.buyer_id=customer THEN a.amount_minor END,CASE WHEN a.buyer_id=customer THEN a.currency END,
    CASE WHEN m.invited THEN '{CONFIRM_SHARE,DECLINE_SHARE}'::text[] ELSE '{}'::text[] END,a.version+m.version,m.created_at,greatest(a.updated_at,m.updated_at)
    FROM (SELECT p.acquisition_id,bool_or(p.state='INVITED') AS invited,sum(p.version)::bigint AS version,min(p.created_at) AS created_at,max(p.updated_at) AS updated_at
        FROM property_operations.acquisition_parties p WHERE p.customer_id=customer AND p.state IN ('INVITED','CONFIRMED') GROUP BY p.acquisition_id) m
    JOIN property_operations.acquisitions a ON a.id=m.acquisition_id
$fn$;
-- +goose StatementEnd

-- The passport keeps the story of a place when its record changes hands.
ALTER FUNCTION property_operations.passport_sections(text,uuid,text) RENAME TO passport_origin_sections;
-- +goose StatementBegin
CREATE FUNCTION property_operations.passport_sections(source text, property uuid, audience text)
RETURNS jsonb LANGUAGE plpgsql STABLE SET search_path=pg_catalog AS $fn$
DECLARE r jsonb := property_operations.passport_origin_sections(source,property,audience); half text := CASE source WHEN 'individual-owner' THEN 'OWNER' ELSE 'BUSINESS' END;
BEGIN
    IF audience NOT IN ('OWNER','BUYER') OR NOT coalesce((r->>'known')::boolean,false) THEN
        RETURN r;
    END IF;
    IF source='business-operations' AND to_regclass('po_business.inventory_edges') IS NOT NULL THEN
        r := r || jsonb_build_object('parcels', (SELECT coalesce(jsonb_agg(jsonb_build_object('id',n.id,'version',n.version,'parcel_ref',coalesce(n.attributes->>'cadastral_reference',n.attributes->>'survey_reference',n.code),'area_sqm',n.attributes->'area_square_metres','name',n.name) ORDER BY n.id),'[]')
            FROM po_business.inventory_edges e JOIN po_business.inventory_nodes n ON n.id=e.parent_id WHERE e.child_id=property AND n.kind='PARCEL' AND n.state IN ('DRAFT','ACTIVE','INACTIVE')));
    END IF;
    RETURN r || jsonb_build_object(
        'earlier_records', (WITH RECURSIVE back AS (
            SELECT l.*,1 AS depth FROM property_operations.property_lineage l WHERE l.to_origin=half AND l.to_property=property
            UNION ALL SELECT l.*,b.depth+1 FROM property_operations.property_lineage l JOIN back b ON l.to_origin=b.from_origin AND l.to_property=b.from_property WHERE b.depth<20)
            SELECT coalesce(jsonb_agg(jsonb_build_object('id',b.id,'relation',b.relation,'since',b.effective_at,'reports',(SELECT coalesce(jsonb_agg(jsonb_build_object('id',c.id,'kind',c.kind,'state',c.state,'standing',c.standing,'signed_at',c.signed_at,'valid_until',c.valid_until) ORDER BY c.id),'[]')
                FROM property_operations.passport_components c WHERE c.source_domain=CASE b.from_origin WHEN 'OWNER' THEN 'individual-owner' ELSE 'business-operations' END AND c.property_id=b.from_property)) ORDER BY b.depth),'[]') FROM back b),
        'later_records', (SELECT coalesce(jsonb_agg(jsonb_build_object('relation',l.relation,'since',l.effective_at) ORDER BY l.id),'[]') FROM property_operations.property_lineage l WHERE l.from_origin=half AND l.from_property=property),
        'purchases', (SELECT coalesce(jsonb_agg(jsonb_build_object('id',a.id,'closed_at',a.closed_at,'title_state',a.title_state,'state',a.state) ORDER BY a.id DESC),'[]') FROM property_operations.acquisitions a WHERE (a.source_domain=source AND a.property_id=property AND a.unit_id IS NULL) OR (a.held_origin=half AND a.held_property=property)));
END $fn$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $guard$
BEGIN
    IF EXISTS (SELECT FROM property_operations.acquisitions) OR EXISTS (SELECT FROM property_operations.property_lineage) THEN
        RAISE EXCEPTION 'retain purchases, claims and the history of properties';
    END IF;
END
$guard$;
-- +goose StatementEnd
DROP FUNCTION property_operations.passport_sections(text,uuid,text);
ALTER FUNCTION property_operations.passport_origin_sections(text,uuid,text) RENAME TO passport_sections;
DROP FUNCTION property_operations.customer_records(uuid);
ALTER FUNCTION property_operations.origin_customer_records(uuid) RENAME TO customer_records;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION property_operations.passport_gate(source text, property uuid, listing_category text, live boolean, at timestamptz)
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
DROP FUNCTION property_operations.sale_facts(text,uuid);
DROP FUNCTION property_operations.closed_sales();
DROP TABLE property_operations.property_lineage, property_operations.claim_notices, property_operations.acquisition_events, property_operations.property_claims, property_operations.acquisition_consents, property_operations.acquisition_parties, property_operations.acquisitions;
