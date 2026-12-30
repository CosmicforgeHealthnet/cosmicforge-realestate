-- +goose Up
-- Building work that a Marketplace customer commissions. It needs no account
-- here: the authority is a bought place whose title was cleared and whose
-- right to build was confirmed, or the holder's permission to a tenant.
CREATE TABLE property_operations.works_permissions (
    id uuid PRIMARY KEY,
    customer_id uuid NOT NULL,
    source_domain text NOT NULL CHECK (source_domain IN ('individual-owner','business-operations')),
    tenancy_id uuid NOT NULL,
    property_id uuid NOT NULL,
    unit_id uuid,
    title text NOT NULL CHECK (length(title) BETWEEN 1 AND 300),
    works text NOT NULL CHECK (length(btrim(works)) BETWEEN 10 AND 2000),
    evidence uuid[] NOT NULL DEFAULT '{}' CHECK (cardinality(evidence) <= 20),
    state text NOT NULL CHECK (state IN ('REQUESTED','GRANTED','REFUSED','WITHDRAWN','REVOKED')),
    conditions text NOT NULL DEFAULT '' CHECK (length(conditions) <= 2000),
    until timestamptz,
    answered_by uuid,
    answered_at timestamptz,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CHECK (state NOT IN ('GRANTED','REFUSED','REVOKED') OR (answered_by IS NOT NULL AND answered_at IS NOT NULL)),
    CHECK (state<>'GRANTED' OR until IS NOT NULL)
);
CREATE UNIQUE INDEX works_permissions_open ON property_operations.works_permissions(customer_id,tenancy_id) WHERE state='REQUESTED';
CREATE INDEX works_permissions_customer ON property_operations.works_permissions(customer_id,id);
CREATE INDEX works_permissions_property ON property_operations.works_permissions(source_domain,property_id,id);

CREATE TABLE property_operations.customer_projects (
    id uuid PRIMARY KEY,
    customer_id uuid NOT NULL,
    acquisition_id uuid REFERENCES property_operations.acquisitions(id),
    permission_id uuid REFERENCES property_operations.works_permissions(id),
    property_ref uuid NOT NULL,
    title text NOT NULL CHECK (length(btrim(title)) BETWEEN 3 AND 200),
    kind text NOT NULL CHECK (kind IN ('NEW_BUILD','EXTENSION','RENOVATION','FIT_OUT')),
    brief jsonb NOT NULL CHECK (jsonb_typeof(brief)='object'),
    state text NOT NULL CHECK (state IN ('DRAFT','ACTIVE','COMPLETED','CANCELLED')),
    end_reason text NOT NULL DEFAULT '' CHECK (length(end_reason) <= 1000),
    budget_minor bigint NOT NULL CHECK (budget_minor BETWEEN 1 AND 9000000000000000),
    changes_minor bigint NOT NULL DEFAULT 0,
    currency text NOT NULL CHECK (currency='NGN'),
    starts_on date NOT NULL,
    ends_on date NOT NULL,
    plan_version bigint NOT NULL DEFAULT 1 CHECK (plan_version > 0),
    completed_at timestamptz,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CHECK (num_nonnulls(acquisition_id,permission_id)=1),
    CHECK (ends_on >= starts_on),
    CHECK (budget_minor+changes_minor > 0),
    CHECK ((state='COMPLETED')=(completed_at IS NOT NULL))
);
CREATE INDEX customer_projects_customer ON property_operations.customer_projects(customer_id,id);
CREATE INDEX customer_projects_acquisition ON property_operations.customer_projects(acquisition_id) WHERE acquisition_id IS NOT NULL;

-- Other confirmed buyers agree to one exact plan. A new plan asks again.
CREATE TABLE property_operations.customer_project_consents (
    project_id uuid NOT NULL REFERENCES property_operations.customer_projects(id),
    customer_id uuid NOT NULL,
    plan_version bigint NOT NULL,
    agreed boolean NOT NULL,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (project_id,customer_id,plan_version)
);
CREATE TRIGGER customer_project_consents_fixed BEFORE UPDATE OR DELETE ON property_operations.customer_project_consents FOR EACH ROW EXECUTE FUNCTION property_operations.passport_fixed();

-- Somebody the customer trusts on site. No permission here ever covers a
-- contract, a payment, a change of the plan or the property itself.
CREATE TABLE property_operations.customer_project_people (
    id uuid PRIMARY KEY,
    project_id uuid NOT NULL REFERENCES property_operations.customer_projects(id),
    customer_id uuid NOT NULL,
    name text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 200),
    permissions text[] NOT NULL CHECK (permissions <@ '{VIEW,EVIDENCE,REPORT_DEFECT}'::text[] AND 'VIEW'=ANY(permissions)),
    state text NOT NULL CHECK (state IN ('INVITED','ACTIVE','DECLINED','ENDED')),
    until timestamptz NOT NULL,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL
);
CREATE UNIQUE INDEX customer_project_people_one ON property_operations.customer_project_people(project_id,customer_id) WHERE state IN ('INVITED','ACTIVE');
CREATE INDEX customer_project_people_customer ON property_operations.customer_project_people(customer_id) WHERE state IN ('INVITED','ACTIVE');

-- What shall stand there. A built unit becomes a property record once.
CREATE TABLE property_operations.customer_project_units (
    id uuid PRIMARY KEY,
    project_id uuid NOT NULL REFERENCES property_operations.customer_projects(id),
    parent_id uuid,
    kind text NOT NULL CHECK (kind IN ('BUILDING','UNIT')),
    code text NOT NULL CHECK (code ~ '^[A-Za-z0-9][A-Za-z0-9 ._/-]{0,39}$'),
    name text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 160),
    floor integer CHECK (floor BETWEEN -10 AND 300),
    bedrooms integer CHECK (bedrooms BETWEEN 0 AND 100),
    bathrooms integer CHECK (bathrooms BETWEEN 0 AND 100),
    area_sqm integer CHECK (area_sqm BETWEEN 1 AND 100000000),
    state text NOT NULL CHECK (state IN ('PLANNED','BUILT','NOT_BUILT')),
    note text NOT NULL DEFAULT '' CHECK (length(note) <= 500),
    record_origin text CHECK (record_origin IN ('OWNER','BUSINESS')),
    record_id uuid,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    UNIQUE (project_id,id),
    FOREIGN KEY (project_id,parent_id) REFERENCES property_operations.customer_project_units(project_id,id) DEFERRABLE INITIALLY DEFERRED,
    CHECK (kind='UNIT' OR parent_id IS NULL),
    CHECK ((record_origin IS NULL)=(record_id IS NULL)),
    CHECK (record_id IS NULL OR state='BUILT')
);
CREATE UNIQUE INDEX customer_project_units_code ON property_operations.customer_project_units(project_id,lower(code));
CREATE UNIQUE INDEX customer_project_units_record ON property_operations.customer_project_units(record_origin,record_id) WHERE record_id IS NOT NULL;

-- One contractor, one independent inspector and one ceiling. It is the grant
-- that Professional Services, Vendor and Artisan and Payment check live.
CREATE TABLE property_operations.customer_project_works (
    id uuid PRIMARY KEY,
    project_id uuid NOT NULL REFERENCES property_operations.customer_projects(id),
    contract_id uuid NOT NULL UNIQUE,
    contractor uuid NOT NULL,
    inspector uuid NOT NULL,
    plan_version bigint NOT NULL,
    grant_data jsonb NOT NULL,
    state text NOT NULL CHECK (state IN ('PENDING','APPROVED','REVOKED')),
    revoked_reason text,
    schedule jsonb,
    handover jsonb,
    handover_at timestamptz,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CHECK (contractor<>inspector),
    CHECK ((state='REVOKED')=(revoked_reason IS NOT NULL)),
    CHECK ((handover IS NULL)=(handover_at IS NULL)),
    CHECK ((id=(grant_data->>'id')::uuid AND state=grant_data->>'state' AND contract_id=(grant_data->>'contract_id')::uuid) IS TRUE),
    CHECK (handover IS NULL OR (schedule IS NOT NULL AND state='APPROVED'
        AND handover->'handover'->>'state'='APPROVED'
        AND handover->'handover'->'outcome'->>'schedule_digest'=schedule->>'digest'
        AND handover->'handover'->'outcome'->>'grant_id'=id::text) IS TRUE)
);
CREATE INDEX customer_project_works_project ON property_operations.customer_project_works(project_id,id);
-- +goose StatementBegin
CREATE FUNCTION property_operations.customer_handover_fixed() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    IF OLD.handover IS NOT NULL THEN RAISE EXCEPTION 'an accepted handover and its commitment stay as they are' USING ERRCODE='23514'; END IF;
    IF TG_OP='DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END $fn$;
-- +goose StatementEnd
CREATE TRIGGER customer_handover_fixed BEFORE UPDATE OR DELETE ON property_operations.customer_project_works FOR EACH ROW EXECUTE FUNCTION property_operations.customer_handover_fixed();

CREATE TABLE property_operations.customer_project_schedules (
    works_id uuid NOT NULL REFERENCES property_operations.customer_project_works(id),
    revision bigint NOT NULL CHECK (revision > 0),
    schedule jsonb NOT NULL,
    replaced_by text NOT NULL CHECK (replaced_by ~ '^[0-9a-f]{64}$'),
    replaced_at timestamptz NOT NULL,
    PRIMARY KEY (works_id,revision)
);
CREATE TRIGGER customer_project_schedules_fixed BEFORE UPDATE OR DELETE ON property_operations.customer_project_schedules FOR EACH ROW EXECUTE FUNCTION property_operations.passport_fixed();

CREATE TABLE property_operations.customer_project_milestones (
    id uuid PRIMARY KEY,
    project_id uuid NOT NULL REFERENCES property_operations.customer_projects(id),
    works_id uuid REFERENCES property_operations.customer_project_works(id),
    position integer NOT NULL CHECK (position BETWEEN 1 AND 200),
    name text NOT NULL CHECK (length(btrim(name)) BETWEEN 2 AND 200),
    description text NOT NULL DEFAULT '' CHECK (length(description) <= 2000),
    after_ids uuid[] NOT NULL DEFAULT '{}' CHECK (cardinality(after_ids) <= 20),
    needs text[] NOT NULL DEFAULT '{}',
    starts_on date NOT NULL,
    ends_on date NOT NULL,
    cost_minor bigint NOT NULL DEFAULT 0 CHECK (cost_minor BETWEEN 0 AND 9000000000000000),
    state text NOT NULL CHECK (state IN ('PLANNED','IN_PROGRESS','REPORTED','INSPECTED','FAILED','REWORK','HELD','ACCEPTED','DROPPED')),
    report text NOT NULL DEFAULT '' CHECK (length(report) <= 2000),
    percent integer NOT NULL DEFAULT 0 CHECK (percent BETWEEN 0 AND 100),
    finding text NOT NULL DEFAULT '' CHECK (length(finding) <= 2000),
    inspected_by uuid,
    inspected_at timestamptz,
    decision text NOT NULL DEFAULT '' CHECK (length(decision) <= 2000),
    accepted_at timestamptz,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CHECK (ends_on >= starts_on),
    CHECK (state NOT IN ('INSPECTED','ACCEPTED') OR (inspected_by IS NOT NULL AND inspected_at IS NOT NULL)),
    CHECK ((state='ACCEPTED')=(accepted_at IS NOT NULL))
);
CREATE INDEX customer_project_milestones_project ON property_operations.customer_project_milestones(project_id,position,id);
CREATE INDEX customer_project_milestones_works ON property_operations.customer_project_milestones(works_id) WHERE works_id IS NOT NULL;

-- Plans, permits, photographs and certificates. A file says who gave it and
-- what is odd about it; only a signed report proves professional work.
CREATE TABLE property_operations.customer_project_files (
    id uuid PRIMARY KEY,
    project_id uuid NOT NULL REFERENCES property_operations.customer_projects(id),
    milestone_id uuid REFERENCES property_operations.customer_project_milestones(id),
    kind text NOT NULL CHECK (kind IN ('SURVEY','DESIGN','STRUCTURAL','APPROVAL','QUANTITIES','SOIL','ENVIRONMENT','PHOTO','VIDEO','WALKTHROUGH','REPORT','CERTIFICATE','WARRANTY','MANUAL','OTHER')),
    title text NOT NULL CHECK (length(btrim(title)) BETWEEN 2 AND 200),
    media_id uuid,
    report_id uuid,
    standing text NOT NULL CHECK (standing IN ('AS_GIVEN','SIGNED_REPORT')),
    replaces uuid REFERENCES property_operations.customer_project_files(id),
    state text NOT NULL CHECK (state IN ('LIVE','REPLACED','WITHDRAWN')),
    given_by text NOT NULL CHECK (given_by IN ('CUSTOMER','REPRESENTATIVE','CONTRACTOR','INSPECTOR')),
    account_id uuid NOT NULL,
    captured_at timestamptz,
    latitude double precision CHECK (latitude BETWEEN -90 AND 90),
    longitude double precision CHECK (longitude BETWEEN -180 AND 180),
    doubts text[] NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL,
    CHECK (num_nonnulls(media_id,report_id)=1),
    CHECK ((standing='SIGNED_REPORT')=(report_id IS NOT NULL)),
    CHECK ((latitude IS NULL)=(longitude IS NULL))
);
CREATE INDEX customer_project_files_project ON property_operations.customer_project_files(project_id,id);
CREATE INDEX customer_project_files_media ON property_operations.customer_project_files(media_id) WHERE media_id IS NOT NULL;
CREATE UNIQUE INDEX customer_project_files_replaces ON property_operations.customer_project_files(replaces) WHERE replaces IS NOT NULL;

CREATE TABLE property_operations.customer_project_changes (
    id uuid PRIMARY KEY,
    project_id uuid NOT NULL REFERENCES property_operations.customer_projects(id),
    works_id uuid REFERENCES property_operations.customer_project_works(id),
    kind text NOT NULL CHECK (kind IN ('SCOPE','COST','TIME')),
    reason text NOT NULL CHECK (length(btrim(reason)) BETWEEN 10 AND 2000),
    amount_minor bigint NOT NULL DEFAULT 0 CHECK (amount_minor BETWEEN -9000000000000000 AND 9000000000000000),
    ends_on date,
    asked_by text NOT NULL CHECK (asked_by IN ('CUSTOMER','CONTRACTOR')),
    account_id uuid NOT NULL,
    state text NOT NULL CHECK (state IN ('PROPOSED','APPROVED','REFUSED','WITHDRAWN')),
    answer text NOT NULL DEFAULT '' CHECK (length(answer) <= 1000),
    answered_at timestamptz,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL,
    CHECK (kind<>'TIME' OR ends_on IS NOT NULL),
    CHECK (kind<>'COST' OR amount_minor<>0),
    CHECK ((state IN ('APPROVED','REFUSED'))=(answered_at IS NOT NULL))
);
CREATE INDEX customer_project_changes_project ON property_operations.customer_project_changes(project_id,id);

CREATE TABLE property_operations.customer_project_aftercare (
    id uuid PRIMARY KEY,
    project_id uuid NOT NULL REFERENCES property_operations.customer_projects(id),
    unit_id uuid REFERENCES property_operations.customer_project_units(id),
    kind text NOT NULL CHECK (kind IN ('CLEANING','SERVICING','INSPECTION','WARRANTY_CHECK')),
    title text NOT NULL CHECK (length(btrim(title)) BETWEEN 2 AND 200),
    due_on date NOT NULL,
    every_days integer CHECK (every_days BETWEEN 1 AND 3650),
    done_at timestamptz,
    note text NOT NULL DEFAULT '' CHECK (length(note) <= 1000),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL
);
CREATE INDEX customer_project_aftercare_project ON property_operations.customer_project_aftercare(project_id,due_on,id);

CREATE TABLE property_operations.customer_project_events (
    id uuid PRIMARY KEY,
    project_id uuid NOT NULL REFERENCES property_operations.customer_projects(id),
    subject text NOT NULL,
    subject_id uuid NOT NULL,
    action text NOT NULL,
    actor_role text NOT NULL,
    actor_id uuid,
    summary text NOT NULL DEFAULT '' CHECK (length(summary) <= 1000),
    created_at timestamptz NOT NULL
);
CREATE INDEX customer_project_events_project ON property_operations.customer_project_events(project_id,id);
CREATE TRIGGER customer_project_events_fixed BEFORE UPDATE OR DELETE ON property_operations.customer_project_events FOR EACH ROW EXECUTE FUNCTION property_operations.passport_fixed();

-- Why work may not go on now; empty when it may.
-- +goose StatementBegin
CREATE FUNCTION property_operations.project_authority(project uuid, at timestamptz) RETURNS text
LANGUAGE sql STABLE SET search_path=pg_catalog AS $fn$
SELECT CASE
    WHEN p.id IS NULL THEN 'PROJECT_NOT_FOUND'
    WHEN p.acquisition_id IS NOT NULL AND a.state NOT IN ('OPEN','ATTACHED','TRANSFERRED') THEN 'PURCHASE_NOT_IN_FORCE'
    WHEN EXISTS (SELECT FROM property_operations.acquisitions n WHERE a.held_property IS NOT NULL AND n.property_id=a.held_property AND n.unit_id IS NULL AND n.id<>a.id AND n.closed_at>a.closed_at) THEN 'SOLD_ON'
    WHEN p.acquisition_id IS NOT NULL AND a.title_state<>'CLEARED' THEN 'TITLE_NOT_CLEARED'
    WHEN p.acquisition_id IS NOT NULL AND (a.build_state<>'CONFIRMED' OR a.build_until<=at) THEN 'NO_RIGHT_TO_BUILD'
    WHEN p.acquisition_id IS NOT NULL AND NOT EXISTS (SELECT FROM property_operations.acquisition_parties x WHERE x.acquisition_id=a.id AND x.customer_id=p.customer_id AND x.state='CONFIRMED') THEN 'NOT_A_BUYER'
    WHEN p.permission_id IS NOT NULL AND (w.state<>'GRANTED' OR w.until<=at) THEN 'NO_PERMISSION'
    WHEN p.permission_id IS NOT NULL AND NOT EXISTS (SELECT FROM property_operations.origin_customer_records(p.customer_id) t WHERE t.kind='tenancy' AND t.id=w.tenancy_id AND t.state NOT IN ('DRAFT','PENDING_SIGNATURE','ENDED','TERMINATED','CANCELLED','EXPIRED','CLOSED')) THEN 'TENANCY_ENDED'
    ELSE '' END
FROM (SELECT project AS id) q LEFT JOIN property_operations.customer_projects p ON p.id=q.id
LEFT JOIN property_operations.acquisitions a ON a.id=p.acquisition_id LEFT JOIN property_operations.works_permissions w ON w.id=p.permission_id
$fn$;
-- +goose StatementEnd

-- Where the place of a project is, as its record says, and who holds a place
-- now. Both stay empty when the record's half is not installed.
-- +goose StatementBegin
CREATE FUNCTION property_operations.project_place(project uuid) RETURNS TABLE(latitude double precision, longitude double precision)
LANGUAGE plpgsql STABLE SET search_path=pg_catalog AS $fn$
DECLARE half text; place uuid;
BEGIN
    SELECT coalesce(a.held_origin,CASE coalesce(a.source_domain,w.source_domain) WHEN 'individual-owner' THEN 'OWNER' ELSE 'BUSINESS' END),coalesce(a.held_property,a.property_id,w.property_id) INTO half,place
        FROM property_operations.customer_projects p LEFT JOIN property_operations.acquisitions a ON a.id=p.acquisition_id LEFT JOIN property_operations.works_permissions w ON w.id=p.permission_id WHERE p.id=project;
    IF half='OWNER' AND to_regclass('po_owner.property_addresses') IS NOT NULL THEN
        RETURN QUERY SELECT x.latitude,x.longitude FROM po_owner.property_addresses x WHERE x.property_id=place;
    ELSIF half='BUSINESS' AND to_regclass('po_business.inventory_nodes') IS NOT NULL THEN
        RETURN QUERY SELECT (n.attributes->>'latitude')::double precision,(n.attributes->>'longitude')::double precision FROM po_business.inventory_nodes n WHERE n.id=place;
    END IF;
END $fn$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION property_operations.place_holder(source text, property uuid) RETURNS TABLE(account_id uuid, organisation_id uuid)
LANGUAGE plpgsql STABLE SET search_path=pg_catalog AS $fn$
BEGIN
    IF source='individual-owner' AND to_regclass('po_owner.properties') IS NOT NULL THEN
        RETURN QUERY SELECT x.owner_account_id,NULL::uuid FROM po_owner.properties x WHERE x.id=property AND x.status<>'ARCHIVED';
    ELSIF source='business-operations' AND to_regclass('po_business.inventory_nodes') IS NOT NULL THEN
        RETURN QUERY SELECT NULL::uuid,n.organisation_id FROM po_business.inventory_nodes n WHERE n.id=property AND n.state NOT IN ('RETIRED','ARCHIVED');
    END IF;
END $fn$;
-- +goose StatementEnd

-- Charges of these projects stand next to those of owners and companies. The
-- payer is the customer; Payment asks here before it collects.
ALTER TABLE property_operations.project_charges DROP CONSTRAINT project_charges_source_domain_check,
    ADD CONSTRAINT project_charges_source_domain_check CHECK (source_domain IN ('individual-owner','business-operations','marketplace'));

ALTER FUNCTION property_operations.customer_records(uuid) RENAME TO purchase_customer_records;
-- +goose StatementBegin
CREATE FUNCTION property_operations.customer_records(customer uuid)
RETURNS TABLE(source_domain text, kind text, id uuid, parent_kind text, parent_id uuid, listing_id uuid, property_id uuid, unit_id uuid, organisation_id uuid,
    state text, title text, starts_at timestamptz, ends_at timestamptz, respond_by timestamptz, amount_minor bigint, currency text, next_actions text[], version bigint, created_at timestamptz, updated_at timestamptz)
LANGUAGE sql STABLE SET search_path=pg_catalog AS $fn$
SELECT * FROM property_operations.purchase_customer_records(customer)
UNION ALL SELECT coalesce(a.source_domain,w.source_domain),'project',p.id,CASE WHEN a.id IS NULL THEN 'tenancy' ELSE 'acquisition' END,coalesce(a.id,w.tenancy_id),NULL,coalesce(a.property_id,w.property_id),coalesce(a.unit_id,w.unit_id),NULL,
    CASE WHEN m.state='INVITED' THEN 'INVITED' ELSE p.state END,p.title,p.starts_on::timestamptz,p.ends_on::timestamptz,NULL,
    CASE WHEN p.customer_id=customer THEN p.budget_minor+p.changes_minor END,CASE WHEN p.customer_id=customer THEN p.currency END,'{}'::text[],p.version+coalesce(m.version,0),p.created_at,greatest(p.updated_at,m.updated_at)
    FROM property_operations.customer_projects p LEFT JOIN property_operations.acquisitions a ON a.id=p.acquisition_id LEFT JOIN property_operations.works_permissions w ON w.id=p.permission_id
    LEFT JOIN property_operations.customer_project_people m ON m.project_id=p.id AND m.customer_id=customer AND m.state IN ('INVITED','ACTIVE')
    WHERE p.customer_id=customer OR m.id IS NOT NULL
UNION ALL SELECT w.source_domain,'works_permission',w.id,'tenancy',w.tenancy_id,NULL,w.property_id,w.unit_id,NULL,w.state,w.title,NULL,w.until,NULL,NULL,NULL,'{}'::text[],w.version,w.created_at,w.updated_at
    FROM property_operations.works_permissions w WHERE w.customer_id=customer
$fn$;
-- +goose StatementEnd

-- A finished building is part of the story of its place: what stands there,
-- which signed papers exist and until when work is under warranty. Prices,
-- suppliers and the people on site are not.
ALTER FUNCTION property_operations.passport_sections(text,uuid,text) RENAME TO passport_purchase_sections;
-- +goose StatementBegin
CREATE FUNCTION property_operations.passport_sections(source text, property uuid, audience text)
RETURNS jsonb LANGUAGE plpgsql STABLE SET search_path=pg_catalog AS $fn$
DECLARE r jsonb := property_operations.passport_purchase_sections(source,property,audience); half text := CASE source WHEN 'individual-owner' THEN 'OWNER' ELSE 'BUSINESS' END;
BEGIN
    IF audience NOT IN ('OWNER','BUYER') OR NOT coalesce((r->>'known')::boolean,false) THEN
        RETURN r;
    END IF;
    RETURN r || jsonb_build_object('construction', (SELECT coalesce(jsonb_agg(jsonb_build_object('id',p.id,'title',p.title,'kind',p.kind,'completed_at',p.completed_at,
        'units',(SELECT coalesce(jsonb_agg(jsonb_build_object('code',u.code,'name',u.name,'kind',u.kind,'floor',u.floor,'bedrooms',u.bedrooms,'area_sqm',u.area_sqm,'record_id',u.record_id) ORDER BY u.kind,u.code),'[]') FROM property_operations.customer_project_units u WHERE u.project_id=p.id AND u.state='BUILT'),
        'papers',(SELECT coalesce(jsonb_agg(jsonb_build_object('id',f.id,'kind',f.kind,'title',f.title,'standing',f.standing,'given_at',f.created_at) ORDER BY f.id),'[]') FROM property_operations.customer_project_files f WHERE f.project_id=p.id AND f.state='LIVE' AND f.kind IN ('SURVEY','DESIGN','STRUCTURAL','APPROVAL','SOIL','ENVIRONMENT','CERTIFICATE','WARRANTY','MANUAL')),
        'warranties',(SELECT coalesce(jsonb_agg(jsonb_build_object('warranty_id',l->'workmanship'->>'warranty_id','terms',l->'workmanship'->>'terms','starts_at',l->'workmanship'->>'starts_at','ends_at',l->'workmanship'->>'ends_at')),'[]') FROM property_operations.customer_project_works k CROSS JOIN LATERAL jsonb_array_elements(k.handover->'handover'->'outcome'->'lines') l WHERE k.project_id=p.id AND k.handover IS NOT NULL AND l->'workmanship' IS NOT NULL)) ORDER BY p.completed_at DESC),'[]')
        FROM property_operations.customer_projects p JOIN property_operations.acquisitions a ON a.id=p.acquisition_id WHERE p.state='COMPLETED' AND a.held_origin=half AND a.held_property=property
            AND EXISTS (SELECT FROM property_operations.property_claims c JOIN property_operations.acquisition_consents k ON k.id=c.consent_id WHERE c.acquisition_id=a.id AND c.state='ATTACHED' AND k.documents)));
END $fn$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $guard$
BEGIN
    IF EXISTS (SELECT FROM property_operations.customer_projects) OR EXISTS (SELECT FROM property_operations.works_permissions) THEN
        RAISE EXCEPTION 'retain customer projects, their contracts and their evidence';
    END IF;
END
$guard$;
-- +goose StatementEnd
DROP FUNCTION property_operations.passport_sections(text,uuid,text);
ALTER FUNCTION property_operations.passport_purchase_sections(text,uuid,text) RENAME TO passport_sections;
DROP FUNCTION property_operations.customer_records(uuid);
ALTER FUNCTION property_operations.purchase_customer_records(uuid) RENAME TO customer_records;
ALTER TABLE property_operations.project_charges DROP CONSTRAINT project_charges_source_domain_check,
    ADD CONSTRAINT project_charges_source_domain_check CHECK (source_domain IN ('individual-owner','business-operations'));
DROP FUNCTION property_operations.project_place(uuid);
DROP FUNCTION property_operations.place_holder(text,uuid);
DROP FUNCTION property_operations.project_authority(uuid,timestamptz);
DROP TABLE property_operations.customer_project_events, property_operations.customer_project_aftercare, property_operations.customer_project_changes, property_operations.customer_project_files, property_operations.customer_project_milestones,
    property_operations.customer_project_schedules, property_operations.customer_project_works, property_operations.customer_project_units, property_operations.customer_project_people, property_operations.customer_project_consents, property_operations.customer_projects, property_operations.works_permissions;
DROP FUNCTION property_operations.customer_handover_fixed();
