-- +goose Up
-- Discovery, clients, requests, quotes, conflicts, mandates and calendar.
-- A client or property of another service is only ever a reference here.

CREATE TABLE offerings (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), created_by uuid NOT NULL REFERENCES domain_accounts(id), service text NOT NULL, title text NOT NULL, description text NOT NULL, practitioner_ids uuid[] NOT NULL CHECK (cardinality(practitioner_ids) BETWEEN 1 AND 50),
    jurisdictions text[] NOT NULL CHECK (cardinality(jurisdictions) BETWEEN 1 AND 60), focus text[] NOT NULL DEFAULT '{}', languages text[] NOT NULL DEFAULT '{}', consultation_modes text[] NOT NULL DEFAULT '{}', accessibility text[] NOT NULL DEFAULT '{}', logo_media_id uuid,
    fee_basis text NOT NULL CHECK (fee_basis IN ('FIXED','HOURLY','MILESTONE','ON_REQUEST')), fee_from_minor bigint CHECK (fee_from_minor>0), fee_to_minor bigint CHECK (fee_to_minor>=fee_from_minor), currency text, turnaround_days int, accepting boolean NOT NULL DEFAULT true,
    state text NOT NULL CHECK (state IN ('DRAFT','PUBLISHED','PAUSED','WITHDRAWN')), published_version int NOT NULL DEFAULT 0, published_at timestamptz, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), CHECK ((fee_from_minor IS NULL)=(currency IS NULL)));
CREATE INDEX offerings_search ON offerings (service) WHERE state='PUBLISHED';
CREATE INDEX offerings_workspace ON offerings (workspace_id,id DESC);
CREATE TRIGGER offerings_guard BEFORE UPDATE OR DELETE ON offerings FOR EACH ROW EXECUTE FUNCTION domain_state_guard('DRAFT>PUBLISHED,PUBLISHED>PAUSED,PAUSED>PUBLISHED,PUBLISHED>WITHDRAWN,PAUSED>WITHDRAWN,DRAFT>WITHDRAWN');
CREATE TABLE offering_versions (offering_id uuid NOT NULL REFERENCES offerings(id), published_version int NOT NULL, content jsonb NOT NULL, published_by uuid NOT NULL, published_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (offering_id,published_version));
CREATE TRIGGER offering_versions_fixed BEFORE UPDATE OR DELETE ON offering_versions FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
CREATE TABLE reputations (workspace_id uuid PRIMARY KEY REFERENCES workspaces(id), completed int NOT NULL DEFAULT 0, rating_sum bigint NOT NULL DEFAULT 0, rating_count int NOT NULL DEFAULT 0, upheld_complaints int NOT NULL DEFAULT 0);

CREATE TABLE clients (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), kind text NOT NULL CHECK (kind IN ('INDIVIDUAL','COMPANY','PLATFORM')), name text NOT NULL, email text NOT NULL DEFAULT '', phone text NOT NULL DEFAULT '', country text NOT NULL DEFAULT '',
    party_domain text NOT NULL DEFAULT '', party_id uuid, party_org uuid, consent_basis text NOT NULL, consent_at timestamptz NOT NULL, relationships jsonb NOT NULL DEFAULT '[]', tags text[] NOT NULL DEFAULT '{}', state text NOT NULL CHECK (state IN ('ACTIVE','INACTIVE','ARCHIVED')), created_by uuid,
    created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), CHECK ((kind='PLATFORM')=(party_id IS NOT NULL)));
CREATE UNIQUE INDEX clients_email ON clients (workspace_id,lower(email)) WHERE email<>'' AND state<>'ARCHIVED';
CREATE UNIQUE INDEX clients_party ON clients (workspace_id,party_domain,coalesce(party_org,party_id)) WHERE party_id IS NOT NULL;
CREATE TRIGGER clients_guard BEFORE UPDATE OR DELETE ON clients FOR EACH ROW EXECUTE FUNCTION domain_state_guard('ACTIVE>INACTIVE,INACTIVE>ACTIVE,ACTIVE>ARCHIVED,INACTIVE>ARCHIVED');
CREATE TABLE leads (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), client_id uuid REFERENCES clients(id), title text NOT NULL, service text NOT NULL DEFAULT '', source text NOT NULL, value_minor bigint CHECK (value_minor>=0), currency text, owner_id uuid NOT NULL, follow_up_at timestamptz, lost_reason text NOT NULL DEFAULT '',
    request_id uuid, state text NOT NULL CHECK (state IN ('NEW','QUALIFIED','PROPOSED','WON','LOST')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX leads_workspace ON leads (workspace_id,state,id DESC);
CREATE TRIGGER leads_guard BEFORE UPDATE OR DELETE ON leads FOR EACH ROW EXECUTE FUNCTION domain_state_guard('NEW>QUALIFIED,NEW>PROPOSED,NEW>LOST,QUALIFIED>PROPOSED,QUALIFIED>LOST,PROPOSED>WON,PROPOSED>LOST,LOST>NEW');
CREATE TABLE client_access (
    id uuid PRIMARY KEY, workspace_id uuid NOT NULL REFERENCES workspaces(id), client_id uuid NOT NULL REFERENCES clients(id), token_hash text NOT NULL UNIQUE, created_by uuid NOT NULL, expires_at timestamptz NOT NULL, revoked_at timestamptz, last_used_at timestamptz, created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX client_access_client ON client_access (client_id);

CREATE TABLE service_requests (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), client_id uuid NOT NULL REFERENCES clients(id), offering_id uuid REFERENCES offerings(id), service text NOT NULL, jurisdiction text NOT NULL, assignee_id uuid REFERENCES domain_accounts(id),
    party_domain text NOT NULL DEFAULT '', party_id uuid, party_org uuid, party_role text NOT NULL, authority_reference text NOT NULL DEFAULT '', origin_type text NOT NULL, origin_id uuid NOT NULL, property_ref uuid, property_label text NOT NULL DEFAULT '', project_ref uuid, sale_ref uuid,
    purpose text NOT NULL, scope text NOT NULL, deliverables text[] NOT NULL DEFAULT '{}', deadline date, currency text NOT NULL, confidential boolean NOT NULL DEFAULT false, joint_group uuid, joint_lead boolean NOT NULL DEFAULT false, answer_reason text NOT NULL DEFAULT '', expires_at timestamptz NOT NULL,
    state text NOT NULL CHECK (state IN ('OPEN','QUOTED','ACCEPTED','DECLINED','REFERRED','WITHDRAWN','EXPIRED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (workspace_id,party_domain,origin_type,origin_id));
CREATE INDEX service_requests_party ON service_requests (party_domain,party_id,id DESC);
CREATE INDEX service_requests_property ON service_requests (property_ref) WHERE property_ref IS NOT NULL;
CREATE TRIGGER service_requests_guard BEFORE UPDATE OR DELETE ON service_requests FOR EACH ROW EXECUTE FUNCTION domain_state_guard('OPEN>QUOTED,OPEN>DECLINED,OPEN>REFERRED,OPEN>WITHDRAWN,OPEN>EXPIRED,QUOTED>OPEN,QUOTED>ACCEPTED,QUOTED>DECLINED,QUOTED>REFERRED,QUOTED>WITHDRAWN,QUOTED>EXPIRED');
CREATE TABLE request_messages (id uuid PRIMARY KEY, request_id uuid NOT NULL REFERENCES service_requests(id), side text NOT NULL CHECK (side IN ('PROVIDER','CLIENT')), author text NOT NULL, body text NOT NULL, created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX request_messages_request ON request_messages (request_id,id);
CREATE TABLE quotes (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), request_id uuid NOT NULL REFERENCES service_requests(id), revision int NOT NULL, basis text NOT NULL CHECK (basis IN ('FIXED','HOURLY','MILESTONE')), currency text NOT NULL, amount_minor bigint NOT NULL CHECK (amount_minor>0), lines jsonb NOT NULL,
    deliverables text[] NOT NULL, assumptions text NOT NULL DEFAULT '', reliance text NOT NULL, exclusions text NOT NULL DEFAULT '', expense_policy text NOT NULL DEFAULT '', expense_cap_minor bigint NOT NULL DEFAULT 0, cancellation_terms text NOT NULL DEFAULT '', no_show_fee_minor bigint NOT NULL DEFAULT 0, starts_on date, ends_on date NOT NULL,
    valid_until timestamptz NOT NULL, digest text NOT NULL, issued_by uuid, issued_at timestamptz, state text NOT NULL CHECK (state IN ('DRAFT','ISSUED','ACCEPTED','DECLINED','WITHDRAWN','EXPIRED','SUPERSEDED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (request_id,revision));
CREATE UNIQUE INDEX quotes_open ON quotes (request_id) WHERE state IN ('ISSUED','ACCEPTED');
CREATE TRIGGER quotes_guard BEFORE UPDATE OR DELETE ON quotes FOR EACH ROW EXECUTE FUNCTION domain_state_guard('DRAFT>ISSUED,DRAFT>WITHDRAWN,ISSUED>ACCEPTED,ISSUED>DECLINED,ISSUED>WITHDRAWN,ISSUED>EXPIRED,ISSUED>SUPERSEDED');
-- +goose StatementBegin
CREATE FUNCTION quote_terms_fixed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.state<>'DRAFT' AND (to_jsonb(NEW)-'{state,version,updated_at}'::text[]) <> (to_jsonb(OLD)-'{state,version,updated_at}'::text[]) THEN RAISE EXCEPTION 'issued quote terms are fixed' USING ERRCODE='23514'; END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER quote_terms_fixed BEFORE UPDATE ON quotes FOR EACH ROW EXECUTE FUNCTION quote_terms_fixed();
CREATE TABLE conflict_checks (
    id uuid PRIMARY KEY, workspace_id uuid NOT NULL REFERENCES workspaces(id), request_id uuid NOT NULL REFERENCES service_requests(id), account_id uuid NOT NULL REFERENCES domain_accounts(id), parties jsonb NOT NULL, interests jsonb NOT NULL, findings jsonb NOT NULL, statement text NOT NULL, outcome text NOT NULL CHECK (outcome IN ('CLEAR','WAIVER_REQUIRED','WAIVED','BLOCKED')),
    digest text NOT NULL, waived_by text NOT NULL DEFAULT '', waived_at timestamptz, created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX conflict_checks_request ON conflict_checks (request_id,id DESC);

CREATE TABLE mandates (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), request_id uuid UNIQUE REFERENCES service_requests(id), quote_id uuid UNIQUE REFERENCES quotes(id), client_id uuid NOT NULL REFERENCES clients(id), service text NOT NULL, jurisdiction text NOT NULL, independent boolean NOT NULL, lead_id uuid NOT NULL REFERENCES domain_accounts(id),
    party_domain text NOT NULL DEFAULT '', party_id uuid, party_org uuid, origin_type text NOT NULL, origin_id uuid NOT NULL, source_fee boolean NOT NULL DEFAULT false, property_ref uuid, property_label text NOT NULL DEFAULT '', project_ref uuid, sale_ref uuid, title text NOT NULL, terms jsonb NOT NULL, terms_digest text NOT NULL,
    currency text NOT NULL, fee_minor bigint NOT NULL DEFAULT 0, expense_cap_minor bigint NOT NULL DEFAULT 0, client_accepted_by text NOT NULL DEFAULT '', client_accepted_at timestamptz, provider_accepted_by uuid, provider_accepted_at timestamptz, provider_credential_id uuid, provider_credential_version bigint,
    starts_on date, ends_on date, joint_group uuid, end_reason text NOT NULL DEFAULT '', ended_by text NOT NULL DEFAULT '', completed_at timestamptz, state text NOT NULL CHECK (state IN ('PENDING','ACTIVE','PAUSED','COMPLETED','TERMINATED','EXPIRED','CLOSED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE UNIQUE INDEX mandates_origin ON mandates (origin_type,origin_id) WHERE source_fee;
CREATE INDEX mandates_workspace ON mandates (workspace_id,state,id DESC);
CREATE INDEX mandates_party ON mandates (party_domain,party_id,id DESC);
CREATE INDEX mandates_property ON mandates (property_ref) WHERE property_ref IS NOT NULL;
CREATE TRIGGER mandates_guard BEFORE UPDATE OR DELETE ON mandates FOR EACH ROW EXECUTE FUNCTION domain_state_guard('PENDING>ACTIVE,PENDING>TERMINATED,PENDING>EXPIRED,ACTIVE>PAUSED,PAUSED>ACTIVE,ACTIVE>COMPLETED,ACTIVE>TERMINATED,PAUSED>TERMINATED,ACTIVE>EXPIRED,PAUSED>EXPIRED,EXPIRED>ACTIVE,COMPLETED>CLOSED,TERMINATED>CLOSED,EXPIRED>CLOSED');
CREATE TABLE mandate_members (
    mandate_id uuid NOT NULL REFERENCES mandates(id), account_id uuid NOT NULL REFERENCES domain_accounts(id), role text NOT NULL CHECK (role IN ('LEAD','MEMBER','REVIEWER','OBSERVER')), discipline text NOT NULL, active boolean NOT NULL DEFAULT true, added_by uuid NOT NULL, added_at timestamptz NOT NULL DEFAULT now(), ended_at timestamptz, PRIMARY KEY (mandate_id,account_id));
CREATE INDEX mandate_members_account ON mandate_members (account_id) WHERE active;
CREATE TABLE mandate_changes (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), mandate_id uuid NOT NULL REFERENCES mandates(id), kind text NOT NULL CHECK (kind IN ('SCOPE','FEE','EXPENSE_CAP','EXTENSION','NO_SHOW_FEE','CANCELLATION_FEE')), description text NOT NULL, amount_minor bigint NOT NULL DEFAULT 0 CHECK (amount_minor>=0), ends_on date, booking_id uuid,
    digest text NOT NULL, proposed_by text NOT NULL, answered_by text NOT NULL DEFAULT '', answered_at timestamptz, state text NOT NULL CHECK (state IN ('PROPOSED','ACCEPTED','DECLINED','WITHDRAWN')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX mandate_changes_mandate ON mandate_changes (mandate_id,id DESC);
CREATE TRIGGER mandate_changes_guard BEFORE UPDATE OR DELETE ON mandate_changes FOR EACH ROW EXECUTE FUNCTION domain_state_guard('PROPOSED>ACCEPTED,PROPOSED>DECLINED,PROPOSED>WITHDRAWN');

CREATE TABLE availability_rules (
    id uuid PRIMARY KEY, account_id uuid NOT NULL REFERENCES domain_accounts(id), workspace_id uuid NOT NULL REFERENCES workspaces(id), weekday int NOT NULL CHECK (weekday BETWEEN 0 AND 6), starts_minute int NOT NULL CHECK (starts_minute BETWEEN 0 AND 1439), ends_minute int NOT NULL CHECK (ends_minute>starts_minute AND ends_minute<=1440), timezone text NOT NULL, kinds text[] NOT NULL DEFAULT '{}', created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX availability_rules_account ON availability_rules (workspace_id,account_id);
CREATE TABLE firm_resources (id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), name text NOT NULL, kind text NOT NULL, active boolean NOT NULL DEFAULT true, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (workspace_id,name));
CREATE TABLE bookings (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), account_id uuid NOT NULL REFERENCES domain_accounts(id), mandate_id uuid REFERENCES mandates(id), request_id uuid REFERENCES service_requests(id), kind text NOT NULL CHECK (kind IN ('CONSULTATION','DOCUMENT_REVIEW','SITE_VISIT','REGISTRY_VISIT','CLOSING','INTERNAL','LEAVE')), mode text NOT NULL CHECK (mode IN ('IN_PERSON','REMOTE')), title text NOT NULL,
    starts_at timestamptz NOT NULL, ends_at timestamptz NOT NULL, timezone text NOT NULL, buffer_minutes int NOT NULL DEFAULT 0, resource_ids uuid[] NOT NULL DEFAULT '{}', directions text NOT NULL DEFAULT '', access_requirements text NOT NULL DEFAULT '', attendee_name text NOT NULL DEFAULT '', attendee_authority text NOT NULL DEFAULT '', representative_id uuid, context_id uuid, reschedules int NOT NULL DEFAULT 0, reason text NOT NULL DEFAULT '',
    reminded_at timestamptz, state text NOT NULL CHECK (state IN ('PROPOSED','CONFIRMED','IN_PROGRESS','COMPLETED','CANCELLED','NO_SHOW')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), CHECK (ends_at>starts_at));
CREATE INDEX bookings_workspace ON bookings (workspace_id,starts_at);
CREATE TRIGGER bookings_guard BEFORE UPDATE OR DELETE ON bookings FOR EACH ROW EXECUTE FUNCTION domain_state_guard('PROPOSED>CONFIRMED,PROPOSED>CANCELLED,CONFIRMED>IN_PROGRESS,CONFIRMED>CANCELLED,CONFIRMED>PROPOSED,CONFIRMED>NO_SHOW,CONFIRMED>COMPLETED,IN_PROGRESS>COMPLETED,IN_PROGRESS>CANCELLED');
-- Time that a person or a resource is committed to, across all workspaces.
CREATE TABLE busy_slots (booking_id uuid NOT NULL REFERENCES bookings(id), subject_id uuid NOT NULL, starts_at timestamptz NOT NULL, ends_at timestamptz NOT NULL, PRIMARY KEY (booking_id,subject_id));
CREATE INDEX busy_slots_subject ON busy_slots (subject_id,starts_at);
-- +goose StatementBegin
CREATE FUNCTION busy_slot_free() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  PERFORM pg_advisory_xact_lock(hashtextextended(NEW.subject_id::text,15));
  IF EXISTS(SELECT FROM busy_slots b WHERE b.subject_id=NEW.subject_id AND b.booking_id<>NEW.booking_id AND b.starts_at<NEW.ends_at AND b.ends_at>NEW.starts_at) THEN RAISE EXCEPTION 'slot taken' USING ERRCODE='23P01'; END IF;
  RETURN NEW;
END $$;
CREATE FUNCTION booking_busy() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE s uuid;
BEGIN
  DELETE FROM busy_slots WHERE booking_id=NEW.id;
  IF NEW.state IN ('CONFIRMED','IN_PROGRESS') THEN
    FOR s IN SELECT x FROM unnest(array_append(NEW.resource_ids,coalesce(NEW.representative_id,NEW.account_id))||NEW.account_id) x GROUP BY x ORDER BY x LOOP
      INSERT INTO busy_slots VALUES(NEW.id,s,NEW.starts_at-NEW.buffer_minutes*interval '1 minute',NEW.ends_at+NEW.buffer_minutes*interval '1 minute');
    END LOOP;
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER busy_slot_free BEFORE INSERT OR UPDATE ON busy_slots FOR EACH ROW EXECUTE FUNCTION busy_slot_free();
CREATE TRIGGER booking_busy AFTER INSERT OR UPDATE ON bookings FOR EACH ROW EXECUTE FUNCTION booking_busy();
CREATE TABLE visit_grants (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, booking_id uuid NOT NULL REFERENCES bookings(id), workspace_id uuid NOT NULL REFERENCES workspaces(id), holder_id uuid NOT NULL REFERENCES domain_accounts(id), scope text NOT NULL, granted_by text NOT NULL, valid_from timestamptz NOT NULL, valid_to timestamptz NOT NULL, used_at timestamptz, left_at timestamptz, revoked_at timestamptz, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE UNIQUE INDEX visit_grants_live ON visit_grants (booking_id,holder_id) WHERE revoked_at IS NULL;
CREATE TABLE visit_records (
    id uuid PRIMARY KEY, booking_id uuid NOT NULL REFERENCES bookings(id), grant_id uuid REFERENCES visit_grants(id), account_id uuid NOT NULL, kind text NOT NULL CHECK (kind IN ('CHECK_IN','CHECK_OUT','DELAY','NO_ACCESS','SAFETY','NOTE')), note text NOT NULL DEFAULT '', consent boolean NOT NULL DEFAULT false, latitude numeric(6,3), longitude numeric(7,3), evidence_ids uuid[] NOT NULL DEFAULT '{}', recorded_at timestamptz NOT NULL, created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX visit_records_booking ON visit_records (booking_id,id);
CREATE TRIGGER visit_records_fixed BEFORE UPDATE OR DELETE ON visit_records FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN IF EXISTS(SELECT FROM offerings) OR EXISTS(SELECT FROM clients) OR EXISTS(SELECT FROM bookings) THEN RAISE EXCEPTION 'client, engagement or calendar records exist; recover forward instead'; END IF; END $$;
-- +goose StatementEnd
DROP TABLE visit_records,visit_grants,busy_slots,bookings,firm_resources,availability_rules,mandate_changes,mandate_members,mandates,conflict_checks,quotes,request_messages,service_requests,client_access,leads,clients,reputations,offering_versions,offerings;
DROP FUNCTION quote_terms_fixed();
DROP FUNCTION busy_slot_free();
DROP FUNCTION booking_busy();
