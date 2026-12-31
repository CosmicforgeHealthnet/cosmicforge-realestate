-- +goose Up

-- How a customer gets into a place for one record of theirs. The holder of
-- the place operates the locks; this is the permission, its limits and its
-- history. It ends with the record, whatever the lock still accepts.
CREATE TABLE property_operations.access_passes (
    id uuid PRIMARY KEY,
    customer_id uuid NOT NULL,
    source_domain text NOT NULL CHECK (source_domain IN ('individual-owner','business-operations')),
    kind text NOT NULL,
    record_id uuid NOT NULL,
    property_id uuid NOT NULL,
    title text NOT NULL CHECK (length(title) <= 300),
    purpose text NOT NULL CHECK (purpose IN ('VIEWING','CHECK_IN','OCCUPANCY','MAINTENANCE','MOVE_IN','MOVE_OUT')),
    method text NOT NULL CHECK (method IN ('CODE','DIGITAL_KEY','KEY','CARD','LOCKBOX','IN_PERSON')),
    device text NOT NULL DEFAULT '' CHECK (length(device) <= 200),
    -- The code is encrypted and opened only by the customer inside the window.
    code_sealed bytea,
    code_key text NOT NULL DEFAULT '',
    fallback text NOT NULL DEFAULT '' CHECK (length(fallback) <= 1000),
    one_time boolean NOT NULL DEFAULT false,
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL CHECK (ends_at > starts_at),
    state text NOT NULL DEFAULT 'ISSUED' CHECK (state IN ('ISSUED','USED','COMPROMISED','REVOKED','ENDED')),
    -- A lock keeps a code until somebody removes it there.
    reset_due boolean NOT NULL DEFAULT false,
    device_failed_at timestamptz,
    checked_at timestamptz NOT NULL,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CHECK ((code_sealed IS NULL) = (code_key = '')),
    CHECK (method NOT IN ('CODE','DIGITAL_KEY','LOCKBOX') OR length(btrim(fallback)) >= 5)
);
CREATE INDEX access_passes_record ON property_operations.access_passes(customer_id,source_domain,kind,record_id);
CREATE INDEX access_passes_property ON property_operations.access_passes(source_domain,property_id,id DESC);
CREATE INDEX access_passes_check ON property_operations.access_passes(checked_at) WHERE state='ISSUED';
CREATE INDEX access_passes_reset ON property_operations.access_passes(updated_at) WHERE reset_due;

CREATE TABLE property_operations.access_pass_events (
    id uuid PRIMARY KEY,
    pass_id uuid NOT NULL REFERENCES property_operations.access_passes(id),
    actor_role text NOT NULL CHECK (actor_role IN ('CUSTOMER','HOLDER','PLATFORM')),
    actor_id uuid,
    action text NOT NULL,
    note text NOT NULL DEFAULT '' CHECK (length(note) <= 1000),
    created_at timestamptz NOT NULL
);
CREATE INDEX access_pass_events_list ON property_operations.access_pass_events(pass_id,id);
CREATE TRIGGER access_pass_events_fixed BEFORE UPDATE OR DELETE ON property_operations.access_pass_events FOR EACH ROW EXECUTE FUNCTION property_operations.passport_fixed();

-- What a buyer or a tenant may read about one deal of theirs before they
-- bind themselves. Every look is kept. A file ends with its date, when it is
-- withdrawn, or with the deal.
CREATE TABLE property_operations.deal_files (
    id uuid PRIMARY KEY,
    source_domain text NOT NULL CHECK (source_domain IN ('individual-owner','business-operations')),
    kind text NOT NULL,
    record_id uuid NOT NULL,
    property_id uuid NOT NULL,
    customer_id uuid NOT NULL,
    media_id uuid NOT NULL,
    category text NOT NULL CHECK (category IN ('TITLE','SURVEY','PLANNING','VALUATION','INSPECTION','TAX','LEGAL','FINANCIAL','SPECIFICATION','PROGRESS','OTHER')),
    title text NOT NULL CHECK (length(title) BETWEEN 3 AND 200),
    expires_at timestamptz NOT NULL,
    withdrawn_at timestamptz,
    shared_by uuid NOT NULL,
    created_at timestamptz NOT NULL,
    CHECK (expires_at > created_at)
);
CREATE UNIQUE INDEX deal_files_once ON property_operations.deal_files(record_id,media_id,customer_id) WHERE withdrawn_at IS NULL;
CREATE INDEX deal_files_property ON property_operations.deal_files(source_domain,property_id,id DESC);
CREATE TABLE property_operations.deal_file_reads (
    id uuid PRIMARY KEY,
    file_id uuid NOT NULL REFERENCES property_operations.deal_files(id),
    read_at timestamptz NOT NULL
);
CREATE INDEX deal_file_reads_file ON property_operations.deal_file_reads(file_id,id);
CREATE TRIGGER deal_file_reads_fixed BEFORE UPDATE OR DELETE ON property_operations.deal_file_reads FOR EACH ROW EXECUTE FUNCTION property_operations.passport_fixed();

-- A customer asks for what they are owed when a promise is not kept. The
-- facts are frozen with the request. Money moves only through a refund of the
-- Payment Service: a remedy records what was agreed and never a payment.
CREATE TABLE property_operations.remedies (
    id uuid PRIMARY KEY,
    source_domain text NOT NULL CHECK (source_domain IN ('individual-owner','business-operations')),
    kind text NOT NULL,
    record_id uuid NOT NULL,
    property_id uuid NOT NULL,
    customer_id uuid NOT NULL,
    title text NOT NULL CHECK (length(title) <= 300),
    reason text NOT NULL CHECK (reason IN ('DELAY','VARIATION','CANCELLATION','UNMET_CONDITION')),
    wanted text NOT NULL CHECK (wanted IN ('REFUND','COMPENSATION','NEW_DATE','OTHER_UNIT','REPAIR','CANCEL_WITH_REFUND')),
    statement text NOT NULL CHECK (length(statement) BETWEEN 10 AND 2000),
    facts jsonb NOT NULL CHECK (jsonb_typeof(facts)='object'),
    qualifies boolean NOT NULL,
    state text NOT NULL DEFAULT 'ASKED' CHECK (state IN ('ASKED','OFFERED','ACCEPTED','REFUSED','DONE','CONFIRMED','ESCALATED','WITHDRAWN')),
    answer text NOT NULL DEFAULT '' CHECK (length(answer) <= 2000),
    amount_minor bigint CHECK (amount_minor > 0 AND amount_minor <= 9000000000000000),
    currency text CHECK (currency ~ '^[A-Z]{3}$'),
    due_on date,
    reference text NOT NULL DEFAULT '' CHECK (length(reference) <= 200),
    answer_by timestamptz NOT NULL,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CHECK ((amount_minor IS NULL) = (currency IS NULL))
);
CREATE UNIQUE INDEX remedies_open ON property_operations.remedies(customer_id,record_id,reason) WHERE state IN ('ASKED','OFFERED','ACCEPTED','DONE','ESCALATED');
CREATE INDEX remedies_property ON property_operations.remedies(source_domain,property_id,id DESC);
CREATE INDEX remedies_late ON property_operations.remedies(answer_by) WHERE state='ASKED';
CREATE TABLE property_operations.remedy_events (
    id uuid PRIMARY KEY,
    remedy_id uuid NOT NULL REFERENCES property_operations.remedies(id),
    actor_role text NOT NULL CHECK (actor_role IN ('CUSTOMER','HOLDER','PLATFORM')),
    actor_id uuid,
    action text NOT NULL,
    note text NOT NULL DEFAULT '' CHECK (length(note) <= 2000),
    created_at timestamptz NOT NULL
);
CREATE INDEX remedy_events_list ON property_operations.remedy_events(remedy_id,id);
CREATE TRIGGER remedy_events_fixed BEFORE UPDATE OR DELETE ON property_operations.remedy_events FOR EACH ROW EXECUTE FUNCTION property_operations.passport_fixed();

-- What an access pass is worth now. The record decides, not the stored state.
-- +goose StatementBegin
CREATE FUNCTION property_operations.record_admits(record_state text) RETURNS boolean LANGUAGE sql IMMUTABLE SET search_path=pg_catalog AS $fn$
SELECT NOT record_state=ANY('{WITHDRAWN,DECLINED,REJECTED,EXPIRED,CANCELLED,CANCELED,ENDED,COMPLETED,CLOSED,LOST,RELEASED,REFUNDED,SETTLED,RESOLVED,NO_SHOW,TERMINATED,CHECKED_OUT,ATTENDED,VERIFIED,SUPERSEDED,VOID,FULLY_REFUNDED,REQUESTED,PENDING,PENDING_PAYMENT,AWAITING_PAYMENT,QUOTED,DRAFT,PROPOSED,SUBMITTED,HOLD,HELD,OFFERED}'::text[])
$fn$;
-- +goose StatementEnd

-- The customer of one agreed visit, stay or lease at one property.
-- +goose StatementBegin
CREATE FUNCTION property_operations.record_customer(source text, record_kind text, record uuid, property uuid) RETURNS TABLE(customer uuid) LANGUAGE plpgsql STABLE SET search_path=pg_catalog AS $fn$
BEGIN
    IF source='individual-owner' AND to_regclass('po_owner.viewing_requests') IS NOT NULL THEN
        RETURN QUERY SELECT x.customer_ref_id FROM po_owner.viewing_requests x WHERE record_kind='viewing' AND x.id=record AND x.property_id=property
            UNION ALL SELECT x.customer_ref_id FROM po_owner.tenancies x WHERE record_kind='tenancy' AND x.id=record AND x.property_id=property
            UNION ALL SELECT x.customer_ref_id FROM po_owner.shortlet_bookings x WHERE record_kind='shortlet' AND x.id=record AND x.property_id=property;
    ELSIF source='business-operations' AND to_regclass('po_business.viewings') IS NOT NULL THEN
        RETURN QUERY SELECT substring(r.ref FROM '^marketplace-service:account:([0-9a-f-]{36})$')::uuid FROM (
            SELECT x.counterparty_reference AS ref FROM po_business.viewings x WHERE record_kind='viewing' AND x.id=record AND property IN (x.property_id,x.scope_id)
            UNION ALL SELECT x.counterparty_reference FROM po_business.tenancies x WHERE record_kind='tenancy' AND x.id=record AND property IN (x.property_id,x.scope_id)) r WHERE r.ref LIKE 'marketplace-service:account:%';
    END IF;
END $fn$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION property_operations.owner_rent(customer uuid)
RETURNS TABLE(source_domain text, kind text, id uuid, parent_kind text, parent_id uuid, listing_id uuid, property_id uuid, unit_id uuid, organisation_id uuid,
    state text, title text, starts_at timestamptz, ends_at timestamptz, respond_by timestamptz, amount_minor bigint, currency text, next_actions text[], version bigint, created_at timestamptz, updated_at timestamptz)
LANGUAGE plpgsql STABLE SET search_path=pg_catalog AS $fn$
BEGIN
    IF to_regclass('po_owner.rent_obligations') IS NOT NULL THEN
        RETURN QUERY SELECT 'individual-owner'::text,'rent_obligation'::text,x.id,'tenancy'::text,x.tenancy_id,t.listing_id,x.property_id,t.unit_id,NULL::uuid,x.status,p.title,x.period_start::timestamptz,x.period_end::timestamptz,x.due_date::timestamptz,
            x.amount_minor,x.currency::text,CASE WHEN t.rent_collection='PLATFORM' AND x.status IN ('SCHEDULED','DUE','OVERDUE') AND x.paid_minor+x.refunded_minor=0 THEN '{PAY}' ELSE '{}' END::text[],x.version,x.created_at,x.updated_at
            FROM po_owner.rent_obligations x JOIN po_owner.tenancies t ON t.id=x.tenancy_id JOIN po_owner.properties p ON p.id=x.property_id WHERE t.customer_ref_id=customer AND x.due_date<=current_date+62;
    END IF;
END $fn$;
-- +goose StatementEnd

-- Whether the financing condition of a deal is met, and nothing else about
-- the customer's finances. The customer allowed exactly this.
CREATE TABLE property_operations.financing_statuses (
    request_id uuid PRIMARY KEY,
    customer_id uuid NOT NULL,
    source_domain text NOT NULL CHECK (source_domain IN ('individual-owner','business-operations')),
    kind text NOT NULL,
    record_id uuid NOT NULL,
    property_id uuid NOT NULL,
    status text NOT NULL CHECK (status IN ('PENDING','MET','NOT_MET','NO_LONGER_SHARED')),
    updated_at timestamptz NOT NULL
);
CREATE INDEX financing_statuses_property ON property_operations.financing_statuses(source_domain,property_id,updated_at DESC);

-- What a customer can pay an owner or a company on the platform now.
-- +goose StatementBegin
CREATE FUNCTION property_operations.customer_payables(customer uuid) RETURNS TABLE(source_domain text, kind text, id uuid) LANGUAGE plpgsql STABLE SET search_path=pg_catalog AS $fn$
BEGIN
    IF to_regclass('po_owner.rent_obligations') IS NOT NULL THEN
        RETURN QUERY SELECT 'individual-owner'::text,'rent_obligation'::text,x.id FROM po_owner.rent_obligations x JOIN po_owner.tenancies t ON t.id=x.tenancy_id WHERE t.customer_ref_id=customer AND t.rent_collection='PLATFORM' AND x.status IN ('SCHEDULED','DUE','OVERDUE') AND x.paid_minor+x.refunded_minor=0
            UNION ALL SELECT 'individual-owner'::text,'deposit',x.id FROM po_owner.deposit_obligations x JOIN po_owner.tenancies t ON t.id=x.tenancy_id WHERE t.customer_ref_id=customer AND t.deposit_handling='PLATFORM' AND x.status='REQUIRED'
            UNION ALL SELECT 'individual-owner'::text,'sale',x.sale_id FROM po_owner.closing_milestones x JOIN po_owner.sale_transactions s ON s.id=x.sale_id WHERE s.buyer_ref_id=customer AND x.kind='PAYMENT' AND x.settlement='PLATFORM' AND x.status='PENDING' AND s.status NOT IN ('INQUIRY','OFFERING','CANCELLED','FAILED','DISPUTED')
            UNION ALL SELECT 'individual-owner'::text,'shortlet',x.id FROM po_owner.shortlet_bookings x WHERE x.customer_ref_id=customer AND x.payment_collection='PLATFORM' AND x.status='PENDING_PAYMENT'
            UNION ALL SELECT 'individual-owner'::text,'shortlet_extension',x.id FROM po_owner.shortlet_booking_extensions x JOIN po_owner.shortlet_bookings k ON k.id=x.booking_id WHERE k.customer_ref_id=customer AND x.payment_collection='PLATFORM' AND x.status='PAYMENT_PENDING';
    END IF;
    IF to_regproc('po_business.market_payables') IS NOT NULL THEN
        RETURN QUERY SELECT 'business-operations'::text,x.domain,x.id FROM po_business.market_payables(customer) x;
    END IF;
END $fn$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION property_operations.customer_records(customer uuid)
RETURNS TABLE(source_domain text, kind text, id uuid, parent_kind text, parent_id uuid, listing_id uuid, property_id uuid, unit_id uuid, organisation_id uuid,
    state text, title text, starts_at timestamptz, ends_at timestamptz, respond_by timestamptz, amount_minor bigint, currency text, next_actions text[], version bigint, created_at timestamptz, updated_at timestamptz)
LANGUAGE sql STABLE SET search_path=pg_catalog AS $fn$
WITH due AS MATERIALIZED (SELECT p.source_domain,p.kind,p.id FROM property_operations.customer_payables(customer) p),
deals AS MATERIALIZED (SELECT x.source_domain,x.kind,x.id,x.parent_kind,x.parent_id,x.listing_id,x.property_id,x.unit_id,x.organisation_id,x.state,x.title,x.starts_at,x.ends_at,x.respond_by,x.amount_minor,x.currency,
    CASE WHEN EXISTS (SELECT FROM due d WHERE d.source_domain=x.source_domain AND d.kind=x.kind AND d.id=x.id) THEN '{PAY}'::text[]||x.next_actions ELSE x.next_actions END AS next_actions,x.version,x.created_at,x.updated_at
    FROM property_operations.deal_customer_records(customer) x)
SELECT * FROM deals
UNION ALL SELECT t.source_domain,'conversation',t.id,t.kind,t.record_id,d.listing_id,t.property_id,NULL,d.organisation_id,
    CASE WHEN t.last_holder>coalesce(t.customer_read,'00000000-0000-0000-0000-000000000000') THEN 'NEW_MESSAGE' ELSE 'OPEN' END,t.title,NULL,NULL,NULL,NULL,NULL,'{}'::text[],t.version,t.created_at,t.updated_at
    FROM property_operations.customer_threads t JOIN deals d ON d.source_domain=t.source_domain AND d.kind=t.kind AND d.id=t.record_id WHERE t.customer_id=customer
UNION ALL SELECT p.source_domain,'access_pass',p.id,p.kind,p.record_id,d.listing_id,p.property_id,NULL,d.organisation_id,
    CASE WHEN p.state<>'ISSUED' THEN p.state WHEN now()>=p.ends_at OR now()>=d.ends_at OR NOT property_operations.record_admits(d.state) THEN 'ENDED' ELSE 'ISSUED' END,p.title,p.starts_at,p.ends_at,NULL,NULL,NULL,'{}'::text[],p.version,p.created_at,p.updated_at
    FROM property_operations.access_passes p JOIN deals d ON d.source_domain=p.source_domain AND d.kind=p.kind AND d.id=p.record_id WHERE p.customer_id=customer
UNION ALL SELECT v.source_domain,'remedy',v.id,v.kind,v.record_id,NULL,v.property_id,NULL,NULL,v.state,v.title,NULL,NULL,v.answer_by,v.amount_minor,v.currency,
    CASE v.state WHEN 'OFFERED' THEN '{ACCEPT,ESCALATE,WITHDRAW}' WHEN 'DONE' THEN '{CONFIRM,ESCALATE}' WHEN 'REFUSED' THEN '{ESCALATE,WITHDRAW}' WHEN 'ASKED' THEN '{WITHDRAW}' ELSE '{}' END::text[],v.version,v.created_at,v.updated_at
    FROM property_operations.remedies v WHERE v.customer_id=customer
-- Rent of the tenant's own lease: what is due, was paid, or comes next.
UNION ALL SELECT r.* FROM property_operations.owner_rent(customer) r
$fn$;
-- +goose StatementEnd

-- The steps that a buyer follows: closing, conditions, building progress and
-- approved changes. Only what the holder recorded; nothing is estimated.
-- +goose StatementBegin
CREATE FUNCTION property_operations.deal_steps(source text, record_kind text, record uuid)
RETURNS TABLE(part text, id uuid, kind text, title text, state text, starts_at timestamptz, due_at timestamptz, promised_at timestamptz, amount_minor bigint, currency text, updated_at timestamptz)
LANGUAGE plpgsql STABLE SET search_path=pg_catalog AS $fn$
BEGIN
    IF source='individual-owner' AND record_kind='sale' AND to_regclass('po_owner.closing_milestones') IS NOT NULL THEN
        RETURN QUERY SELECT 'CLOSING'::text,x.id,x.kind,x.title,x.status,NULL::timestamptz,x.due_date::timestamptz,s.target_closing_date::timestamptz,x.amount_minor,CASE WHEN x.amount_minor IS NOT NULL THEN s.currency::text END,x.updated_at
            FROM po_owner.closing_milestones x JOIN po_owner.sale_transactions s ON s.id=x.sale_id WHERE x.sale_id=record
        UNION ALL SELECT 'CONDITION',x.id,x.category,x.title,x.status,NULL,NULL,NULL,NULL,NULL,x.updated_at FROM po_owner.due_diligence_items x WHERE x.sale_id=record;
    ELSIF source='business-operations' AND record_kind IN ('sale_transaction','land_transaction') AND to_regclass('po_business.closing_milestones') IS NOT NULL THEN
        RETURN QUERY SELECT 'CLOSING'::text,x.id,x.kind,x.title,x.state,x.starts_at,x.ends_at,NULL::timestamptz,x.amount_minor,x.currency,x.updated_at FROM po_business.closing_milestones x WHERE x.subject_id=record;
    ELSIF source='business-operations' AND record_kind='development_allocation' AND to_regclass('po_business.development_allocations') IS NOT NULL THEN
        RETURN QUERY SELECT 'CONSTRUCTION'::text,x.id,x.kind,x.title,x.state,x.starts_at,x.ends_at,
                (SELECT (f->>'due_at')::timestamptz FROM jsonb_array_elements(CASE WHEN jsonb_typeof(a.attributes->'frozen_milestone_schedule')='array' THEN a.attributes->'frozen_milestone_schedule' ELSE '[]' END) f WHERE f->>'milestone_id'=x.id::text LIMIT 1),NULL::bigint,NULL::text,x.updated_at
            FROM po_business.development_allocations a JOIN po_business.construction_milestones x ON x.organisation_id=a.organisation_id AND x.scope_id=a.scope_id WHERE a.id=record
        UNION ALL SELECT 'VARIATION',x.id,x.kind,x.title,x.state,NULL,NULL,NULL,NULL,NULL,x.updated_at
            FROM po_business.development_allocations a JOIN po_business.project_variations x ON x.organisation_id=a.organisation_id AND x.scope_id=a.scope_id AND x.state IN ('APPROVED','IMPLEMENTED') AND x.created_at>=a.created_at WHERE a.id=record;
    END IF;
END $fn$;
-- +goose StatementEnd

-- The times that a private owner opened for visits, with room left.
-- +goose StatementBegin
CREATE FUNCTION property_operations.open_slots(listing uuid) RETURNS TABLE(id uuid, mode text, starts_at timestamptz, ends_at timestamptz, places_left integer) LANGUAGE plpgsql STABLE SET search_path=pg_catalog AS $fn$
BEGIN
    IF to_regclass('po_owner.viewing_slots') IS NOT NULL THEN
        RETURN QUERY SELECT x.id,x.mode,x.starts_at,x.ends_at,x.capacity-x.booked FROM po_owner.viewing_slots x JOIN po_owner.listings l ON l.id=x.listing_id
            WHERE x.listing_id=listing AND l.status='PUBLISHED' AND x.status='OPEN' AND x.booked<x.capacity AND x.starts_at>now() ORDER BY x.starts_at,x.id LIMIT 100;
    END IF;
END $fn$;
-- +goose StatementEnd

-- The customer of one deal. Who holds the place is checked apart.
-- +goose StatementBegin
CREATE FUNCTION property_operations.deal_customer(source text, record_kind text, record uuid) RETURNS TABLE(customer uuid) LANGUAGE plpgsql STABLE SET search_path=pg_catalog AS $fn$
BEGIN
    IF source='individual-owner' AND to_regclass('po_owner.sale_transactions') IS NOT NULL THEN
        RETURN QUERY SELECT x.buyer_ref_id FROM po_owner.sale_transactions x WHERE record_kind='sale' AND x.id=record AND x.buyer_ref_id IS NOT NULL
            UNION ALL SELECT x.customer_ref_id FROM po_owner.tenancies x WHERE record_kind='tenancy' AND x.id=record
            UNION ALL SELECT x.customer_ref_id FROM po_owner.shortlet_bookings x WHERE record_kind='shortlet' AND x.id=record;
    ELSIF source='business-operations' AND to_regclass('po_business.sale_transactions') IS NOT NULL THEN
        RETURN QUERY SELECT substring(r.ref FROM '^marketplace-service:account:([0-9a-f-]{36})$')::uuid FROM (
            SELECT x.counterparty_reference AS ref FROM po_business.sale_offers x WHERE record_kind='sale_transaction' AND x.parent_id=record AND x.state='ACCEPTED'
            UNION ALL SELECT x.counterparty_reference FROM po_business.land_transactions x WHERE record_kind='land_transaction' AND x.id=record
            UNION ALL SELECT x.counterparty_reference FROM po_business.development_allocations x WHERE record_kind='development_allocation' AND x.id=record
            UNION ALL SELECT x.counterparty_reference FROM po_business.tenancies x WHERE record_kind='tenancy' AND x.id=record) r WHERE r.ref LIKE 'marketplace-service:account:%';
    END IF;
END $fn$;
-- +goose StatementEnd

-- The data room that a private seller opened for this buyer.
-- +goose StatementBegin
CREATE FUNCTION property_operations.owner_room(customer uuid, record uuid) RETURNS TABLE(room uuid) LANGUAGE plpgsql STABLE SET search_path=pg_catalog AS $fn$
BEGIN
    IF to_regclass('po_owner.data_rooms') IS NOT NULL THEN
        RETURN QUERY SELECT r.id FROM po_owner.data_rooms r WHERE r.sale_id=record AND r.status='OPEN' AND EXISTS (SELECT FROM po_owner.data_room_grants g WHERE g.data_room_id=r.id AND g.grantee_domain='marketplace' AND g.grantee_ref_id=customer AND g.revoked_at IS NULL AND g.expires_at>now());
    END IF;
END $fn$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $guard$
BEGIN
    IF EXISTS (SELECT FROM property_operations.access_passes) OR EXISTS (SELECT FROM property_operations.financing_statuses) OR EXISTS (SELECT FROM property_operations.deal_files) OR EXISTS (SELECT FROM property_operations.remedies) THEN
        RAISE EXCEPTION 'retain access, shared files and remedies';
    END IF;
END
$guard$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION property_operations.customer_records(customer uuid)
RETURNS TABLE(source_domain text, kind text, id uuid, parent_kind text, parent_id uuid, listing_id uuid, property_id uuid, unit_id uuid, organisation_id uuid,
    state text, title text, starts_at timestamptz, ends_at timestamptz, respond_by timestamptz, amount_minor bigint, currency text, next_actions text[], version bigint, created_at timestamptz, updated_at timestamptz)
LANGUAGE sql STABLE SET search_path=pg_catalog AS $fn$
WITH deals AS MATERIALIZED (SELECT * FROM property_operations.deal_customer_records(customer))
SELECT * FROM deals
UNION ALL SELECT t.source_domain,'conversation',t.id,t.kind,t.record_id,d.listing_id,t.property_id,NULL,d.organisation_id,
    CASE WHEN t.last_holder>coalesce(t.customer_read,'00000000-0000-0000-0000-000000000000') THEN 'NEW_MESSAGE' ELSE 'OPEN' END,t.title,NULL,NULL,NULL,NULL,NULL,'{}'::text[],t.version,t.created_at,t.updated_at
    FROM property_operations.customer_threads t JOIN deals d ON d.source_domain=t.source_domain AND d.kind=t.kind AND d.id=t.record_id WHERE t.customer_id=customer
$fn$;
-- +goose StatementEnd
DROP TABLE property_operations.remedy_events, property_operations.remedies, property_operations.deal_file_reads, property_operations.deal_files, property_operations.access_pass_events, property_operations.access_passes, property_operations.financing_statuses;
DROP FUNCTION property_operations.customer_payables(uuid), property_operations.open_slots(uuid), property_operations.owner_room(uuid,uuid), property_operations.deal_customer(text,text,uuid), property_operations.deal_steps(text,text,uuid), property_operations.owner_rent(uuid), property_operations.record_admits(text), property_operations.record_customer(text,text,uuid,uuid);
