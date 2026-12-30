-- +goose Up
-- Company offers of property for sale, rent, lease and off-plan purchase, and
-- one reading of every record that names a Marketplace customer. The offer has its
-- own state guard; the records keep theirs. Staff drafts never reach it,
-- and next_actions is the only list of what a customer may do with a record.
CREATE TABLE market_offers (
 id uuid PRIMARY KEY CHECK(substring(id::text,15,1)='7'),organisation_id uuid NOT NULL REFERENCES organisations(id),scope_kind text NOT NULL,scope_id uuid NOT NULL,property_id uuid,parent_id uuid,subject_id uuid,
 kind text NOT NULL,state text NOT NULL,title text NOT NULL CHECK(length(title) BETWEEN 3 AND 200),counterparty_reference text NOT NULL DEFAULT '' CHECK(length(counterparty_reference)<=300),external_reference text NOT NULL DEFAULT '' CHECK(length(external_reference)<=300),
 amount_minor bigint CHECK(amount_minor IS NULL OR amount_minor BETWEEN 0 AND 1000000000000000),currency text CHECK(currency IS NULL OR currency~'^[A-Z]{3}$'),starts_at timestamptz,ends_at timestamptz,
 attributes jsonb NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(attributes)='object' AND octet_length(attributes::text)<=65536),evidence_refs jsonb NOT NULL DEFAULT '[]' CHECK(jsonb_typeof(evidence_refs)='array' AND jsonb_array_length(evidence_refs)<=50),
 approval_id uuid,assigned_to uuid REFERENCES business_accounts(id),last_actor_id uuid REFERENCES business_accounts(id),last_action text NOT NULL DEFAULT 'CREATED',closed_at timestamptz,
 version bigint NOT NULL DEFAULT 1 CHECK(version>0),created_by uuid REFERENCES business_accounts(id),created_by_service text NOT NULL DEFAULT coalesce(nullif(current_setting('business.actor_service',true),''),''),created_at timestamptz NOT NULL DEFAULT now(),updated_at timestamptz NOT NULL DEFAULT now(),
 CHECK(created_by IS NOT NULL OR created_by_service<>''),CHECK((amount_minor IS NULL)=(currency IS NULL)),FOREIGN KEY(organisation_id,approval_id) REFERENCES approval_requests(organisation_id,id),
 CHECK(kind IN ('RENT','SALE','COMMERCIAL_LEASE','LAND_SALE','LAND_LEASE','OFF_PLAN')),CHECK(state IN ('DRAFT','IN_REVIEW','PUBLISHED','PAUSED','COMPLETED','WITHDRAWN')),
 CHECK(scope_kind=CASE WHEN kind IN ('LAND_SALE','LAND_LEASE') THEN 'PARCEL' WHEN kind='OFF_PLAN' THEN 'DEVELOPMENT' ELSE 'PROPERTY' END),CHECK((scope_kind='PROPERTY')=(property_id IS NOT NULL) AND (property_id IS NULL OR property_id=scope_id)),FOREIGN KEY(organisation_id,property_id) REFERENCES properties(organisation_id,id),FOREIGN KEY(organisation_id,scope_id) REFERENCES inventory_nodes(organisation_id,id),UNIQUE(organisation_id,id)
);
CREATE INDEX market_offers_scope ON market_offers(organisation_id,scope_id,state,created_at DESC,id);
CREATE TRIGGER market_offers_guard BEFORE UPDATE OR DELETE ON market_offers FOR EACH ROW EXECUTE FUNCTION business_ops_state_guard('DRAFT>IN_REVIEW,PAUSED>IN_REVIEW,IN_REVIEW>PUBLISHED,IN_REVIEW>DRAFT,PUBLISHED>PAUSED,PAUSED>PUBLISHED,DRAFT>WITHDRAWN,IN_REVIEW>WITHDRAWN,PUBLISHED>WITHDRAWN,PAUSED>WITHDRAWN,PUBLISHED>COMPLETED,PAUSED>COMPLETED');

CREATE UNIQUE INDEX market_offers_one_live ON market_offers(organisation_id,scope_id,coalesce(subject_id,scope_id),kind) WHERE state IN ('IN_REVIEW','PUBLISHED','PAUSED');
CREATE INDEX market_offers_live ON market_offers(state,updated_at,id);
-- When the worker last checked that a live offer may stay public.
CREATE TABLE market_offer_checks(offer_id uuid PRIMARY KEY REFERENCES market_offers(id),created_at timestamptz NOT NULL,problems jsonb NOT NULL CHECK(jsonb_typeof(problems)='array'));

-- What a customer did, as Marketplace signed it. The row is the evidence that
-- the record refers to; it never changes.
CREATE TABLE market_customer_actions(id uuid PRIMARY KEY CHECK(substring(id::text,15,1)='7'),organisation_id uuid NOT NULL REFERENCES organisations(id),domain text NOT NULL,record_id uuid NOT NULL,
 customer_id uuid NOT NULL,action text NOT NULL,request_key text NOT NULL CHECK(length(request_key) BETWEEN 8 AND 200),request_digest text NOT NULL CHECK(request_digest~'^[0-9a-f]{64}$'),statement text NOT NULL DEFAULT '' CHECK(length(statement)<=4000),created_at timestamptz NOT NULL,UNIQUE(customer_id,request_key));
CREATE INDEX market_customer_actions_record ON market_customer_actions(organisation_id,record_id,id);
-- +goose StatementBegin
CREATE FUNCTION market_customer_actions_fixed() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 RAISE EXCEPTION 'a customer action is never changed' USING ERRCODE='23514';
END $$;
-- +goose StatementEnd
CREATE TRIGGER market_customer_actions_fixed BEFORE UPDATE OR DELETE ON market_customer_actions FOR EACH ROW EXECUTE FUNCTION market_customer_actions_fixed();

-- A viewing may also take place on land that carries no property yet.
-- +goose StatementBegin
DO $viewings$
DECLARE c record;
BEGIN
 FOR c IN SELECT conname FROM pg_constraint WHERE conrelid='viewings'::regclass AND contype='c' AND (pg_get_constraintdef(oid) LIKE '%scope_kind%' OR pg_get_constraintdef(oid) LIKE '%property_id%') LOOP
  EXECUTE format('ALTER TABLE viewings DROP CONSTRAINT %I',c.conname);
 END LOOP;
END $viewings$;
-- +goose StatementEnd
ALTER TABLE viewings ADD CONSTRAINT viewings_scope CHECK((scope_kind='PROPERTY' AND property_id=scope_id) OR (scope_kind='PARCEL' AND property_id IS NULL));

-- Every record of the companies that names one customer. Roots are found by
-- the customer's reference; what hangs under them follows by parent or subject.
-- +goose StatementBegin
CREATE FUNCTION market_customer_records(ref text)
RETURNS TABLE(organisation_id uuid,domain text,id uuid,parent_id uuid,subject_id uuid,property_id uuid,scope_id uuid,kind text,state text,title text,amount_minor bigint,currency text,starts_at timestamptz,ends_at timestamptz,version bigint,created_at timestamptz,updated_at timestamptz,market jsonb,next_actions text[])
LANGUAGE sql STABLE SET search_path FROM CURRENT AS $fn$
WITH roots(org,id) AS (
 SELECT t.organisation_id,t.id FROM tenancies t WHERE t.counterparty_reference=ref
 UNION ALL SELECT t.organisation_id,t.id FROM rental_applications t WHERE t.counterparty_reference=ref
 UNION ALL SELECT t.organisation_id,t.id FROM commercial_deals t WHERE t.counterparty_reference=ref
 UNION ALL SELECT t.organisation_id,t.id FROM land_transactions t WHERE t.counterparty_reference=ref
 UNION ALL SELECT t.organisation_id,t.parent_id FROM sale_offers t WHERE t.counterparty_reference=ref AND t.state='ACCEPTED')
SELECT x.organisation_id,'viewing'::text AS domain,x.id,x.parent_id,x.subject_id,x.property_id,x.scope_id,x.kind,x.state,x.title,x.amount_minor,x.currency,x.starts_at,x.ends_at,x.version,x.created_at,x.updated_at,x.attributes->'market' AS market,CASE x.state WHEN 'REQUESTED' THEN '{CANCEL}'::text[] WHEN 'CONFIRMED' THEN '{CANCEL,RESCHEDULE}'::text[] WHEN 'COMPLETED' THEN '{GIVE_FEEDBACK}'::text[] WHEN 'ATTENDED' THEN '{GIVE_FEEDBACK}'::text[] ELSE '{}'::text[] END AS next_actions FROM viewings x WHERE x.id IN (SELECT y.id FROM viewings y WHERE y.counterparty_reference=ref)
UNION ALL
SELECT x.organisation_id,'rental_application'::text AS domain,x.id,x.parent_id,x.subject_id,x.property_id,x.scope_id,x.kind,x.state,x.title,x.amount_minor,x.currency,x.starts_at,x.ends_at,x.version,x.created_at,x.updated_at,x.attributes->'market' AS market,CASE x.state WHEN 'SUBMITTED' THEN '{WITHDRAW,PROVIDE_EVIDENCE}'::text[] WHEN 'SCREENING' THEN '{WITHDRAW,PROVIDE_EVIDENCE}'::text[] WHEN 'APPROVED' THEN '{WITHDRAW}'::text[] WHEN 'REJECTED' THEN '{REQUEST_REVIEW}'::text[] ELSE '{}'::text[] END AS next_actions FROM rental_applications x WHERE x.id IN (SELECT y.id FROM rental_applications y WHERE y.counterparty_reference=ref)
UNION ALL
SELECT x.organisation_id,'rental_offer'::text AS domain,x.id,x.parent_id,x.subject_id,x.property_id,x.scope_id,x.kind,x.state,x.title,x.amount_minor,x.currency,x.starts_at,x.ends_at,x.version,x.created_at,x.updated_at,x.attributes->'market' AS market,CASE x.state WHEN 'ISSUED' THEN '{ACCEPT,DECLINE}'::text[] ELSE '{}'::text[] END AS next_actions FROM rental_offers x WHERE x.id IN (SELECT y.id FROM rental_offers y WHERE y.counterparty_reference=ref UNION SELECT y.id FROM roots r JOIN rental_offers y ON y.organisation_id=r.org AND y.parent_id=r.id WHERE y.counterparty_reference NOT LIKE 'marketplace-service:account:%') AND x.state<>'DRAFT'
UNION ALL
SELECT x.organisation_id,'tenancy'::text AS domain,x.id,x.parent_id,x.subject_id,x.property_id,x.scope_id,x.kind,x.state,x.title,x.amount_minor,x.currency,x.starts_at,x.ends_at,x.version,x.created_at,x.updated_at,x.attributes->'market' AS market,CASE x.state WHEN 'ACTIVE' THEN '{GIVE_NOTICE,REPORT_PROBLEM}' WHEN 'NOTICE_GIVEN' THEN '{REPORT_PROBLEM}'::text[] ELSE '{}'::text[] END AS next_actions FROM tenancies x WHERE x.id IN (SELECT y.id FROM tenancies y WHERE y.counterparty_reference=ref) AND x.state<>'DRAFT'
UNION ALL
SELECT x.organisation_id,'agreement'::text AS domain,x.id,x.parent_id,x.subject_id,x.property_id,x.scope_id,x.kind,x.state,x.title,x.amount_minor,x.currency,x.starts_at,x.ends_at,x.version,x.created_at,x.updated_at,x.attributes->'market' AS market,CASE x.state WHEN 'ISSUED' THEN '{SIGN,REQUEST_CHANGES}'::text[] ELSE '{}'::text[] END AS next_actions FROM agreements x WHERE x.id IN (SELECT y.id FROM agreements y WHERE y.counterparty_reference=ref UNION SELECT y.id FROM roots r JOIN agreements y ON y.organisation_id=r.org AND y.subject_id=r.id WHERE y.counterparty_reference NOT LIKE 'marketplace-service:account:%') AND x.state<>'DRAFT'
UNION ALL
SELECT x.organisation_id,'rent_obligation'::text AS domain,x.id,x.parent_id,x.subject_id,x.property_id,x.scope_id,x.kind,x.state,x.title,x.amount_minor,x.currency,x.starts_at,x.ends_at,x.version,x.created_at,x.updated_at,x.attributes->'market' AS market,'{}'::text[] AS next_actions FROM rent_obligations x WHERE x.id IN (SELECT y.id FROM rent_obligations y WHERE y.counterparty_reference=ref UNION SELECT y.id FROM roots r JOIN rent_obligations y ON y.organisation_id=r.org AND y.subject_id=r.id WHERE y.counterparty_reference NOT LIKE 'marketplace-service:account:%')
UNION ALL
SELECT x.organisation_id,'deposit_obligation'::text AS domain,x.id,x.parent_id,x.subject_id,x.property_id,x.scope_id,x.kind,x.state,x.title,x.amount_minor,x.currency,x.starts_at,x.ends_at,x.version,x.created_at,x.updated_at,x.attributes->'market' AS market,CASE x.state WHEN 'HELD' THEN '{DISPUTE}'::text[] WHEN 'RELEASE_REQUESTED' THEN '{DISPUTE}'::text[] ELSE '{}'::text[] END AS next_actions FROM deposit_obligations x WHERE x.id IN (SELECT y.id FROM deposit_obligations y WHERE y.counterparty_reference=ref UNION SELECT y.id FROM roots r JOIN deposit_obligations y ON y.organisation_id=r.org AND y.subject_id=r.id WHERE y.counterparty_reference NOT LIKE 'marketplace-service:account:%')
UNION ALL
SELECT x.organisation_id,'notice'::text AS domain,x.id,x.parent_id,x.subject_id,x.property_id,x.scope_id,x.kind,x.state,x.title,x.amount_minor,x.currency,x.starts_at,x.ends_at,x.version,x.created_at,x.updated_at,x.attributes->'market' AS market,CASE x.state WHEN 'SERVED' THEN '{ACKNOWLEDGE,DISPUTE}'::text[] WHEN 'ACKNOWLEDGED' THEN '{DISPUTE}'::text[] ELSE '{}'::text[] END AS next_actions FROM notices x WHERE x.id IN (SELECT y.id FROM notices y WHERE y.counterparty_reference=ref UNION SELECT y.id FROM roots r JOIN notices y ON y.organisation_id=r.org AND y.subject_id=r.id WHERE y.counterparty_reference NOT LIKE 'marketplace-service:account:%') AND x.state<>'DRAFT'
UNION ALL
SELECT x.organisation_id,'renewal_case'::text AS domain,x.id,x.parent_id,x.subject_id,x.property_id,x.scope_id,x.kind,x.state,x.title,x.amount_minor,x.currency,x.starts_at,x.ends_at,x.version,x.created_at,x.updated_at,x.attributes->'market' AS market,CASE x.state WHEN 'OFFERED' THEN '{ACCEPT,DECLINE,COUNTER}'::text[] ELSE '{}'::text[] END AS next_actions FROM renewal_cases x WHERE x.id IN (SELECT y.id FROM renewal_cases y WHERE y.counterparty_reference=ref UNION SELECT y.id FROM roots r JOIN renewal_cases y ON y.organisation_id=r.org AND y.subject_id=r.id WHERE y.counterparty_reference NOT LIKE 'marketplace-service:account:%')
UNION ALL
SELECT x.organisation_id,'move_out_case'::text AS domain,x.id,x.parent_id,x.subject_id,x.property_id,x.scope_id,x.kind,x.state,x.title,x.amount_minor,x.currency,x.starts_at,x.ends_at,x.version,x.created_at,x.updated_at,x.attributes->'market' AS market,CASE x.state WHEN 'SETTLEMENT_PROPOSED' THEN '{ACCEPT,DISPUTE}'::text[] ELSE '{}'::text[] END AS next_actions FROM move_out_cases x WHERE x.id IN (SELECT y.id FROM move_out_cases y WHERE y.counterparty_reference=ref UNION SELECT y.id FROM roots r JOIN move_out_cases y ON y.organisation_id=r.org AND y.subject_id=r.id WHERE y.counterparty_reference NOT LIKE 'marketplace-service:account:%')
UNION ALL
SELECT x.organisation_id,'commercial_deal'::text AS domain,x.id,x.parent_id,x.subject_id,x.property_id,x.scope_id,x.kind,x.state,x.title,x.amount_minor,x.currency,x.starts_at,x.ends_at,x.version,x.created_at,x.updated_at,x.attributes->'market' AS market,CASE x.state WHEN 'LEAD' THEN '{WITHDRAW,PROVIDE_EVIDENCE}'::text[] WHEN 'LOI' THEN '{WITHDRAW,COUNTER,PROVIDE_EVIDENCE}'::text[] WHEN 'NEGOTIATION' THEN '{WITHDRAW,COUNTER,PROVIDE_EVIDENCE}'::text[] WHEN 'APPROVED' THEN '{WITHDRAW}'::text[] ELSE '{}'::text[] END AS next_actions FROM commercial_deals x WHERE x.id IN (SELECT y.id FROM commercial_deals y WHERE y.counterparty_reference=ref)
UNION ALL
SELECT x.organisation_id,'commercial_loi'::text AS domain,x.id,x.parent_id,x.subject_id,x.property_id,x.scope_id,x.kind,x.state,x.title,x.amount_minor,x.currency,x.starts_at,x.ends_at,x.version,x.created_at,x.updated_at,x.attributes->'market' AS market,CASE x.state WHEN 'ISSUED' THEN '{SIGN}'::text[] ELSE '{}'::text[] END AS next_actions FROM commercial_lois x WHERE x.id IN (SELECT y.id FROM commercial_lois y WHERE y.counterparty_reference=ref UNION SELECT y.id FROM roots r JOIN commercial_lois y ON y.organisation_id=r.org AND y.parent_id=r.id WHERE y.counterparty_reference NOT LIKE 'marketplace-service:account:%') AND x.state<>'DRAFT'
UNION ALL
SELECT x.organisation_id,'commercial_terms'::text AS domain,x.id,x.parent_id,x.subject_id,x.property_id,x.scope_id,x.kind,x.state,x.title,x.amount_minor,x.currency,x.starts_at,x.ends_at,x.version,x.created_at,x.updated_at,x.attributes->'market' AS market,'{}'::text[] AS next_actions FROM commercial_terms x WHERE x.id IN (SELECT y.id FROM commercial_terms y WHERE y.counterparty_reference=ref UNION SELECT y.id FROM roots r JOIN commercial_terms y ON y.organisation_id=r.org AND y.parent_id=r.id WHERE y.counterparty_reference NOT LIKE 'marketplace-service:account:%')
UNION ALL
SELECT x.organisation_id,'sale_offer'::text AS domain,x.id,x.parent_id,x.subject_id,x.property_id,x.scope_id,x.kind,x.state,x.title,x.amount_minor,x.currency,x.starts_at,x.ends_at,x.version,x.created_at,x.updated_at,x.attributes->'market' AS market,CASE x.state WHEN 'SUBMITTED' THEN '{WITHDRAW}'::text[] WHEN 'COUNTERED' THEN '{WITHDRAW,ACCEPT_COUNTER}'::text[] ELSE '{}'::text[] END AS next_actions FROM sale_offers x WHERE x.id IN (SELECT y.id FROM sale_offers y WHERE y.counterparty_reference=ref)
UNION ALL
SELECT x.organisation_id,'sale_transaction'::text AS domain,x.id,x.parent_id,x.subject_id,x.property_id,x.scope_id,x.kind,x.state,x.title,x.amount_minor,x.currency,x.starts_at,x.ends_at,x.version,x.created_at,x.updated_at,x.attributes->'market' AS market,CASE x.state WHEN 'APPROVED' THEN '{RAISE_CONDITION}'::text[] WHEN 'CONTRACTED' THEN '{RAISE_CONDITION}'::text[] WHEN 'UNDER_OFFER' THEN '{RAISE_CONDITION}'::text[] ELSE '{}'::text[] END AS next_actions FROM sale_transactions x WHERE x.id IN (SELECT o.parent_id FROM sale_offers o WHERE o.counterparty_reference=ref AND o.state='ACCEPTED')
UNION ALL
SELECT x.organisation_id,'land_transaction'::text AS domain,x.id,x.parent_id,x.subject_id,x.property_id,x.scope_id,x.kind,x.state,x.title,x.amount_minor,x.currency,x.starts_at,x.ends_at,x.version,x.created_at,x.updated_at,x.attributes->'market' AS market,CASE x.state WHEN 'DRAFT' THEN '{WITHDRAW,PROVIDE_EVIDENCE}'::text[] WHEN 'DUE_DILIGENCE' THEN '{WITHDRAW,RAISE_CONDITION,PROVIDE_EVIDENCE}'::text[] WHEN 'APPROVED' THEN '{WITHDRAW,RAISE_CONDITION}'::text[] ELSE '{}'::text[] END AS next_actions FROM land_transactions x WHERE x.id IN (SELECT y.id FROM land_transactions y WHERE y.counterparty_reference=ref)
UNION ALL
SELECT x.organisation_id,'land_terms'::text AS domain,x.id,x.parent_id,x.subject_id,x.property_id,x.scope_id,x.kind,x.state,x.title,x.amount_minor,x.currency,x.starts_at,x.ends_at,x.version,x.created_at,x.updated_at,x.attributes->'market' AS market,'{}'::text[] AS next_actions FROM land_terms x WHERE x.id IN (SELECT y.id FROM land_terms y WHERE y.counterparty_reference=ref UNION SELECT y.id FROM roots r JOIN land_terms y ON y.organisation_id=r.org AND y.parent_id=r.id WHERE y.counterparty_reference NOT LIKE 'marketplace-service:account:%')
UNION ALL
SELECT x.organisation_id,'due_diligence_item'::text AS domain,x.id,x.parent_id,x.subject_id,x.property_id,x.scope_id,x.kind,x.state,x.title,x.amount_minor,x.currency,x.starts_at,x.ends_at,x.version,x.created_at,x.updated_at,x.attributes->'market' AS market,CASE x.state WHEN 'OPEN' THEN '{PROVIDE_EVIDENCE}'::text[] ELSE '{}'::text[] END AS next_actions FROM due_diligence_items x WHERE x.id IN (SELECT y.id FROM due_diligence_items y WHERE y.counterparty_reference=ref UNION SELECT y.id FROM roots r JOIN due_diligence_items y ON y.organisation_id=r.org AND y.subject_id=r.id WHERE y.counterparty_reference NOT LIKE 'marketplace-service:account:%')
UNION ALL
SELECT x.organisation_id,'closing_milestone'::text AS domain,x.id,x.parent_id,x.subject_id,x.property_id,x.scope_id,x.kind,x.state,x.title,x.amount_minor,x.currency,x.starts_at,x.ends_at,x.version,x.created_at,x.updated_at,x.attributes->'market' AS market,CASE x.state WHEN 'PENDING' THEN '{SUBMIT_EVIDENCE}'::text[] WHEN 'REJECTED' THEN '{SUBMIT_EVIDENCE}'::text[] ELSE '{}'::text[] END AS next_actions FROM closing_milestones x WHERE x.id IN (SELECT y.id FROM closing_milestones y WHERE y.counterparty_reference=ref UNION SELECT y.id FROM roots r JOIN closing_milestones y ON y.organisation_id=r.org AND y.subject_id=r.id WHERE y.counterparty_reference NOT LIKE 'marketplace-service:account:%')
UNION ALL
SELECT x.organisation_id,'development_allocation'::text AS domain,x.id,x.parent_id,x.subject_id,x.property_id,x.scope_id,x.kind,x.state,x.title,x.amount_minor,x.currency,x.starts_at,x.ends_at,x.version,x.created_at,x.updated_at,x.attributes->'market' AS market,CASE x.state WHEN 'HELD' THEN '{RELEASE}'::text[] WHEN 'RESERVED' THEN '{RELEASE}'::text[] WHEN 'CONTRACTED' THEN '{REPORT_SNAG}'::text[] WHEN 'HANDED_OVER' THEN '{REPORT_SNAG}'::text[] ELSE '{}'::text[] END AS next_actions FROM development_allocations x WHERE x.id IN (SELECT y.id FROM development_allocations y WHERE y.counterparty_reference=ref)
UNION ALL
SELECT x.organisation_id,'snag_item'::text AS domain,x.id,x.parent_id,x.subject_id,x.property_id,x.scope_id,x.kind,x.state,x.title,x.amount_minor,x.currency,x.starts_at,x.ends_at,x.version,x.created_at,x.updated_at,x.attributes->'market' AS market,CASE x.state WHEN 'FIXED' THEN '{VERIFY,REOPEN}'::text[] ELSE '{}'::text[] END AS next_actions FROM snag_items x WHERE x.id IN (SELECT y.id FROM snag_items y WHERE y.counterparty_reference=ref)
UNION ALL
SELECT x.organisation_id,'maintenance_request'::text AS domain,x.id,x.parent_id,x.subject_id,x.property_id,x.scope_id,x.kind,x.state,x.title,NULL::bigint,NULL::text,x.starts_at,x.ends_at,x.version,x.created_at,x.updated_at,x.attributes->'market' AS market,'{}'::text[] AS next_actions FROM maintenance_requests x WHERE x.id IN (SELECT y.id FROM maintenance_requests y WHERE y.counterparty_reference=ref)
UNION ALL
SELECT x.organisation_id,'dispute'::text AS domain,x.id,x.parent_id,x.subject_id,x.property_id,x.scope_id,x.kind,x.state,x.title,x.amount_minor,x.currency,x.starts_at,x.ends_at,x.version,x.created_at,x.updated_at,x.attributes->'market' AS market,CASE x.state WHEN 'OPEN' THEN '{PROVIDE_EVIDENCE,WITHDRAW}'::text[] WHEN 'EVIDENCE_COLLECTION' THEN '{PROVIDE_EVIDENCE,WITHDRAW}'::text[] ELSE '{}'::text[] END AS next_actions FROM disputes x WHERE x.id IN (SELECT y.id FROM disputes y WHERE y.counterparty_reference=ref)
$fn$;
-- +goose StatementEnd
-- The function starts from the customer; each table finds that customer by index.
CREATE INDEX viewings_customer ON viewings(counterparty_reference,updated_at) WHERE counterparty_reference LIKE 'marketplace-service:account:%';
CREATE INDEX rental_applications_customer ON rental_applications(counterparty_reference,updated_at) WHERE counterparty_reference LIKE 'marketplace-service:account:%';
CREATE INDEX tenancies_customer ON tenancies(counterparty_reference,updated_at) WHERE counterparty_reference LIKE 'marketplace-service:account:%';
CREATE INDEX commercial_deals_customer ON commercial_deals(counterparty_reference,updated_at) WHERE counterparty_reference LIKE 'marketplace-service:account:%';
CREATE INDEX sale_offers_customer ON sale_offers(counterparty_reference,updated_at) WHERE counterparty_reference LIKE 'marketplace-service:account:%';
CREATE INDEX land_transactions_customer ON land_transactions(counterparty_reference,updated_at) WHERE counterparty_reference LIKE 'marketplace-service:account:%';
CREATE INDEX development_allocations_customer ON development_allocations(counterparty_reference,updated_at) WHERE counterparty_reference LIKE 'marketplace-service:account:%';
CREATE INDEX snag_items_customer ON snag_items(counterparty_reference,updated_at) WHERE counterparty_reference LIKE 'marketplace-service:account:%';
CREATE INDEX maintenance_requests_customer ON maintenance_requests(counterparty_reference,updated_at) WHERE counterparty_reference LIKE 'marketplace-service:account:%';
CREATE INDEX disputes_customer ON disputes(counterparty_reference,updated_at) WHERE counterparty_reference LIKE 'marketplace-service:account:%';
CREATE INDEX rental_offers_customer ON rental_offers(counterparty_reference,updated_at) WHERE counterparty_reference LIKE 'marketplace-service:account:%';
CREATE INDEX agreements_customer ON agreements(counterparty_reference,updated_at) WHERE counterparty_reference LIKE 'marketplace-service:account:%';
CREATE INDEX rent_obligations_customer ON rent_obligations(counterparty_reference,updated_at) WHERE counterparty_reference LIKE 'marketplace-service:account:%';
CREATE INDEX deposit_obligations_customer ON deposit_obligations(counterparty_reference,updated_at) WHERE counterparty_reference LIKE 'marketplace-service:account:%';
CREATE INDEX notices_customer ON notices(counterparty_reference,updated_at) WHERE counterparty_reference LIKE 'marketplace-service:account:%';
CREATE INDEX renewal_cases_customer ON renewal_cases(counterparty_reference,updated_at) WHERE counterparty_reference LIKE 'marketplace-service:account:%';
CREATE INDEX move_out_cases_customer ON move_out_cases(counterparty_reference,updated_at) WHERE counterparty_reference LIKE 'marketplace-service:account:%';
CREATE INDEX commercial_lois_customer ON commercial_lois(counterparty_reference,updated_at) WHERE counterparty_reference LIKE 'marketplace-service:account:%';
CREATE INDEX commercial_terms_customer ON commercial_terms(counterparty_reference,updated_at) WHERE counterparty_reference LIKE 'marketplace-service:account:%';
CREATE INDEX land_terms_customer ON land_terms(counterparty_reference,updated_at) WHERE counterparty_reference LIKE 'marketplace-service:account:%';
CREATE INDEX due_diligence_items_customer ON due_diligence_items(counterparty_reference,updated_at) WHERE counterparty_reference LIKE 'marketplace-service:account:%';
CREATE INDEX closing_milestones_customer ON closing_milestones(counterparty_reference,updated_at) WHERE counterparty_reference LIKE 'marketplace-service:account:%';
CREATE INDEX agreements_customer_subject ON agreements(organisation_id,subject_id) WHERE subject_id IS NOT NULL;
CREATE INDEX closing_milestones_customer_subject ON closing_milestones(organisation_id,subject_id) WHERE subject_id IS NOT NULL;
CREATE INDEX commercial_lois_customer_parent ON commercial_lois(organisation_id,parent_id) WHERE parent_id IS NOT NULL;
CREATE INDEX commercial_terms_customer_parent ON commercial_terms(organisation_id,parent_id) WHERE parent_id IS NOT NULL;
CREATE INDEX deposit_obligations_customer_subject ON deposit_obligations(organisation_id,subject_id) WHERE subject_id IS NOT NULL;
CREATE INDEX due_diligence_items_customer_subject ON due_diligence_items(organisation_id,subject_id) WHERE subject_id IS NOT NULL;
CREATE INDEX land_terms_customer_parent ON land_terms(organisation_id,parent_id) WHERE parent_id IS NOT NULL;
CREATE INDEX move_out_cases_customer_subject ON move_out_cases(organisation_id,subject_id) WHERE subject_id IS NOT NULL;
CREATE INDEX notices_customer_subject ON notices(organisation_id,subject_id) WHERE subject_id IS NOT NULL;
CREATE INDEX renewal_cases_customer_subject ON renewal_cases(organisation_id,subject_id) WHERE subject_id IS NOT NULL;
CREATE INDEX rent_obligations_customer_subject ON rent_obligations(organisation_id,subject_id) WHERE subject_id IS NOT NULL;
CREATE INDEX rental_offers_customer_parent ON rental_offers(organisation_id,parent_id) WHERE parent_id IS NOT NULL;

-- +goose Down
DROP FUNCTION market_customer_records(text);
DROP INDEX viewings_customer;
DROP INDEX rental_applications_customer;
DROP INDEX tenancies_customer;
DROP INDEX commercial_deals_customer;
DROP INDEX sale_offers_customer;
DROP INDEX land_transactions_customer;
DROP INDEX development_allocations_customer;
DROP INDEX snag_items_customer;
DROP INDEX maintenance_requests_customer;
DROP INDEX disputes_customer;
DROP INDEX rental_offers_customer;
DROP INDEX agreements_customer;
DROP INDEX rent_obligations_customer;
DROP INDEX deposit_obligations_customer;
DROP INDEX notices_customer;
DROP INDEX renewal_cases_customer;
DROP INDEX move_out_cases_customer;
DROP INDEX commercial_lois_customer;
DROP INDEX commercial_terms_customer;
DROP INDEX land_terms_customer;
DROP INDEX due_diligence_items_customer;
DROP INDEX closing_milestones_customer;
DROP INDEX agreements_customer_subject;
DROP INDEX closing_milestones_customer_subject;
DROP INDEX commercial_lois_customer_parent;
DROP INDEX commercial_terms_customer_parent;
DROP INDEX deposit_obligations_customer_subject;
DROP INDEX due_diligence_items_customer_subject;
DROP INDEX land_terms_customer_parent;
DROP INDEX move_out_cases_customer_subject;
DROP INDEX notices_customer_subject;
DROP INDEX renewal_cases_customer_subject;
DROP INDEX rent_obligations_customer_subject;
DROP INDEX rental_offers_customer_parent;
ALTER TABLE viewings DROP CONSTRAINT viewings_scope;
ALTER TABLE viewings ADD CONSTRAINT viewings_scope CHECK(scope_kind='PROPERTY' AND property_id=scope_id) NOT VALID;
DROP TABLE market_customer_actions;
DROP FUNCTION market_customer_actions_fixed();
DROP TABLE market_offer_checks;
DROP TABLE market_offers;
