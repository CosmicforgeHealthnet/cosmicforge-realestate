-- +goose Up
-- PS-W01: canonical native identity (confirmation, recovery, second factor,
-- devices), one personal workspace per account, firms with invited members,
-- multi-credential associations and scoped restrictions. Existing ids, rows
-- and columns are kept; legacy writers keep working through the triggers.

-- +goose StatementBegin
CREATE FUNCTION ps_uuid7() RETURNS uuid LANGUAGE sql VOLATILE AS $$
  SELECT encode(set_bit(set_bit(overlay(uuid_send(gen_random_uuid()) PLACING substring(int8send(floor(extract(epoch FROM clock_timestamp())*1000)::bigint) FROM 3) FROM 1 FOR 6),52,1),53,1),'hex')::uuid
$$;
-- +goose StatementEnd

ALTER TABLE domain_accounts DROP CONSTRAINT domain_accounts_status_check,
    ADD CONSTRAINT domain_accounts_status_check CHECK (status IN ('PENDING_VERIFICATION','ACTIVE','SUSPENDED','CLOSED')),
    ADD COLUMN email_confirmed_at timestamptz,
    ADD COLUMN locale   text NOT NULL DEFAULT 'en' CHECK (locale ~ '^[a-z]{2}(-[A-Z]{2})?$'),
    ADD COLUMN timezone text NOT NULL DEFAULT 'Africa/Lagos' CHECK (length(timezone) BETWEEN 1 AND 64);
-- +goose StatementBegin
CREATE FUNCTION account_status_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP='DELETE' THEN RAISE EXCEPTION 'accounts are retained' USING ERRCODE='23514'; END IF;
  IF OLD.status='CLOSED' AND NEW.status<>'CLOSED' THEN RAISE EXCEPTION 'a closed account stays closed' USING ERRCODE='23514'; END IF;
  IF OLD.status='PENDING_VERIFICATION' AND NEW.status NOT IN ('PENDING_VERIFICATION','CLOSED') AND NEW.email_confirmed_at IS NULL THEN
    RAISE EXCEPTION 'the email address is not confirmed' USING ERRCODE='23514'; END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER account_status_guard BEFORE UPDATE OR DELETE ON domain_accounts FOR EACH ROW EXECUTE FUNCTION account_status_guard();

CREATE TABLE auth_devices (
    id uuid PRIMARY KEY, account_id uuid NOT NULL REFERENCES domain_accounts(id), device_key_hash text NOT NULL, name text NOT NULL DEFAULT '', platform text NOT NULL DEFAULT '',
    first_seen_at timestamptz NOT NULL DEFAULT now(), last_seen_at timestamptz NOT NULL DEFAULT now(), revoked_at timestamptz, UNIQUE (account_id,device_key_hash));

CREATE TABLE auth_challenges (
    id uuid PRIMARY KEY, account_id uuid NOT NULL REFERENCES domain_accounts(id), purpose text NOT NULL CHECK (purpose IN ('CONFIRM_EMAIL','RESET_PASSWORD','EMAIL_CHANGE')),
    email text NOT NULL, code_hash text NOT NULL, session_id uuid REFERENCES auth_sessions(id), attempts int NOT NULL DEFAULT 0, max_attempts int NOT NULL DEFAULT 5,
    delivery_state text NOT NULL DEFAULT 'PENDING' CHECK (delivery_state IN ('PENDING','ACCEPTED','FAILED')), delivery_attempts int NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL, expires_at timestamptz NOT NULL, consumed_at timestamptz, superseded_at timestamptz);
CREATE INDEX auth_challenges_account ON auth_challenges (account_id,purpose,created_at DESC);
CREATE INDEX auth_challenges_undelivered ON auth_challenges (created_at) WHERE delivery_state='PENDING' AND consumed_at IS NULL AND superseded_at IS NULL;

CREATE TABLE auth_factors (
    id uuid PRIMARY KEY, account_id uuid NOT NULL REFERENCES domain_accounts(id), state text NOT NULL CHECK (state IN ('PENDING','ACTIVE','REMOVED')),
    secret_key_id text NOT NULL, secret_sealed bytea NOT NULL, last_step bigint NOT NULL DEFAULT 0, created_at timestamptz NOT NULL DEFAULT now(), confirmed_at timestamptz, removed_at timestamptz);
CREATE UNIQUE INDEX auth_factors_one ON auth_factors (account_id,state) WHERE state<>'REMOVED';
CREATE TABLE auth_recovery_codes (
    id uuid PRIMARY KEY, factor_id uuid NOT NULL REFERENCES auth_factors(id), account_id uuid NOT NULL REFERENCES domain_accounts(id), code_hash text NOT NULL, used_at timestamptz, UNIQUE (factor_id,code_hash));
CREATE TABLE auth_mfa_logins (
    id uuid PRIMARY KEY, account_id uuid NOT NULL REFERENCES domain_accounts(id), token_hash text NOT NULL UNIQUE, attempts int NOT NULL DEFAULT 0, created_at timestamptz NOT NULL DEFAULT now(), expires_at timestamptz NOT NULL, consumed_at timestamptz);
CREATE TABLE auth_rate_events (id uuid PRIMARY KEY, kind text NOT NULL, key_hash text NOT NULL, created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX auth_rate_events_key ON auth_rate_events (kind,key_hash,created_at DESC);
CREATE TABLE account_security_events (
    id uuid PRIMARY KEY, account_id uuid NOT NULL REFERENCES domain_accounts(id), kind text NOT NULL, session_id uuid, device_id uuid, ip_hash text, metadata jsonb NOT NULL DEFAULT '{}', created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX account_security_events_account ON account_security_events (account_id,id DESC);
CREATE TRIGGER account_security_events_fixed BEFORE UPDATE OR DELETE ON account_security_events FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();

-- Firms: a legal entity whose verification, signatory authority and staff
-- credentials are separate facts.
CREATE TABLE firms (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, state text NOT NULL DEFAULT 'UNVERIFIED' CHECK (state IN ('UNVERIFIED','UNDER_REVIEW','VERIFIED','REJECTED','EXPIRED','SUSPENDED','CLOSED')),
    kind text NOT NULL CHECK (kind IN ('SOLO','PARTNERSHIP','CONSULTANCY','MULTIDISCIPLINARY','PRINCIPAL_CONTRACTOR')), legal_name text NOT NULL CHECK (length(legal_name) BETWEEN 3 AND 150), trading_name text NOT NULL DEFAULT '',
    registration_number text NOT NULL, registration_country text NOT NULL, registered_address text NOT NULL, service_regions text[] NOT NULL DEFAULT '{}', workforce_size int,
    representative_id uuid NOT NULL REFERENCES domain_accounts(id), representative_verified_at timestamptz, verification_id uuid, verification_reference text, dossier_digest text, verified_at timestamptz, expires_at timestamptz,
    denied_permissions text[] NOT NULL DEFAULT '{}', policy_version bigint NOT NULL DEFAULT 1, contractor_company_id uuid UNIQUE REFERENCES professional_contractor_companies(id),
    created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), CHECK (state<>'VERIFIED' OR verification_id IS NOT NULL));
CREATE UNIQUE INDEX firms_registration ON firms (registration_country,upper(registration_number)) WHERE state IN ('UNDER_REVIEW','VERIFIED','SUSPENDED');
CREATE TRIGGER firms_guard BEFORE UPDATE OR DELETE ON firms FOR EACH ROW EXECUTE FUNCTION domain_state_guard('UNVERIFIED>UNDER_REVIEW,REJECTED>UNDER_REVIEW,EXPIRED>UNDER_REVIEW,VERIFIED>UNDER_REVIEW,UNDER_REVIEW>VERIFIED,UNDER_REVIEW>REJECTED,VERIFIED>EXPIRED,VERIFIED>SUSPENDED,SUSPENDED>VERIFIED,UNVERIFIED>CLOSED,REJECTED>CLOSED,EXPIRED>CLOSED,VERIFIED>CLOSED');
CREATE TABLE firm_people (
    id uuid PRIMARY KEY, firm_id uuid NOT NULL REFERENCES firms(id), full_name text NOT NULL, capacity text NOT NULL CHECK (capacity IN ('PARTNER','DIRECTOR','BENEFICIAL_OWNER','SIGNATORY')), ownership_bps int CHECK (ownership_bps BETWEEN 1 AND 10000), account_id uuid REFERENCES domain_accounts(id),
    ended_at timestamptz, created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX firm_people_firm ON firm_people (firm_id);
CREATE TABLE firm_units (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, firm_id uuid NOT NULL REFERENCES firms(id), kind text NOT NULL CHECK (kind IN ('BRANCH','DEPARTMENT')), name text NOT NULL, region text NOT NULL DEFAULT '', parent_id uuid REFERENCES firm_units(id), active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (firm_id,kind,name));

CREATE TABLE workspaces (
    id uuid PRIMARY KEY, kind text NOT NULL CHECK (kind IN ('PERSONAL','FIRM')), account_id uuid UNIQUE REFERENCES domain_accounts(id), firm_id uuid UNIQUE REFERENCES firms(id),
    name text NOT NULL, state text NOT NULL DEFAULT 'ACTIVE' CHECK (state IN ('ACTIVE','CLOSED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((kind='PERSONAL')=(account_id IS NOT NULL) AND (kind='FIRM')=(firm_id IS NOT NULL)));
CREATE TABLE workspace_memberships (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), account_id uuid NOT NULL REFERENCES domain_accounts(id),
    state text NOT NULL CHECK (state IN ('ACTIVE','SUSPENDED','REVOKED','LEFT')), roles text[] NOT NULL CHECK (cardinality(roles) BETWEEN 1 AND 6), unit_id uuid REFERENCES firm_units(id), title text NOT NULL DEFAULT '', weekly_capacity_hours int NOT NULL DEFAULT 40 CHECK (weekly_capacity_hours BETWEEN 0 AND 100),
    approval_limit_minor bigint CHECK (approval_limit_minor>=0), approval_currency text, expires_at timestamptz, ended_reason text, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (workspace_id,account_id));
CREATE INDEX workspace_memberships_account ON workspace_memberships (account_id) WHERE state='ACTIVE';
CREATE TRIGGER workspace_memberships_guard BEFORE UPDATE OR DELETE ON workspace_memberships FOR EACH ROW EXECUTE FUNCTION domain_state_guard('ACTIVE>SUSPENDED,SUSPENDED>ACTIVE,ACTIVE>REVOKED,SUSPENDED>REVOKED,ACTIVE>LEFT,SUSPENDED>LEFT,REVOKED>ACTIVE,LEFT>ACTIVE');
CREATE TABLE firm_invitations (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), email text NOT NULL, roles text[] NOT NULL, unit_id uuid REFERENCES firm_units(id), title text NOT NULL DEFAULT '',
    state text NOT NULL CHECK (state IN ('INVITED','ACCEPTED','DECLINED','REVOKED','EXPIRED')), role_policy_version int NOT NULL, invited_by uuid NOT NULL REFERENCES domain_accounts(id), accepted_by uuid REFERENCES domain_accounts(id), expires_at timestamptz NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE UNIQUE INDEX firm_invitations_open ON firm_invitations (workspace_id,email) WHERE state='INVITED';
CREATE TRIGGER firm_invitations_guard BEFORE UPDATE OR DELETE ON firm_invitations FOR EACH ROW EXECUTE FUNCTION domain_state_guard('INVITED>ACCEPTED,INVITED>DECLINED,INVITED>REVOKED,INVITED>EXPIRED');
CREATE TABLE notices (
    id uuid PRIMARY KEY, account_id uuid REFERENCES domain_accounts(id), workspace_id uuid REFERENCES workspaces(id), recipient_domain text NOT NULL, recipient_id uuid NOT NULL, email text NOT NULL DEFAULT '', kind text NOT NULL, urgent boolean NOT NULL DEFAULT false, title text NOT NULL, message text NOT NULL, link_type text NOT NULL DEFAULT '', link_id uuid,
    dedupe_key text NOT NULL UNIQUE, state text NOT NULL DEFAULT 'PENDING' CHECK (state IN ('PENDING','ACCEPTED','FAILED')), attempts int NOT NULL DEFAULT 0, next_attempt_at timestamptz NOT NULL DEFAULT now(), notification_id uuid, read_at timestamptz, created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX notices_due ON notices (urgent DESC,next_attempt_at) WHERE state='PENDING';
CREATE INDEX notices_account ON notices (account_id,id DESC);
CREATE TABLE firm_dossiers (
    id uuid PRIMARY KEY, firm_id uuid NOT NULL REFERENCES firms(id), purpose text NOT NULL CHECK (purpose IN ('REGISTRATION','SUCCESSION')), representative_id uuid NOT NULL REFERENCES domain_accounts(id), registration_media_id uuid NOT NULL, signatory_media_id uuid NOT NULL,
    digest text NOT NULL, details jsonb NOT NULL DEFAULT '{}', verification_id uuid NOT NULL UNIQUE, verification_reference text NOT NULL, outcome text NOT NULL DEFAULT 'UNDER_REVIEW' CHECK (outcome IN ('UNDER_REVIEW','VERIFIED','REJECTED','EXPIRED')), decided_at timestamptz, submitted_by uuid NOT NULL REFERENCES domain_accounts(id), created_at timestamptz NOT NULL DEFAULT now());
CREATE UNIQUE INDEX firm_dossiers_open ON firm_dossiers (firm_id) WHERE outcome='UNDER_REVIEW';

ALTER TABLE auth_sessions ADD COLUMN step_up_at timestamptz, ADD COLUMN step_up_method text CHECK (step_up_method IN ('PASSWORD','TOTP','RECOVERY_CODE')), ADD COLUMN workspace_id uuid REFERENCES workspaces(id), ADD COLUMN device_id uuid REFERENCES auth_devices(id), ADD COLUMN ip_hash text, ADD COLUMN mfa_at timestamptz;

-- Exactly one personal workspace per account, also for accounts created by a
-- previous image while both versions run.
-- +goose StatementBegin
CREATE FUNCTION personal_workspace() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE w uuid := ps_uuid7();
BEGIN
  INSERT INTO workspaces(id,kind,account_id,name) VALUES(w,'PERSONAL',NEW.id,NEW.display_name);
  INSERT INTO workspace_memberships(id,workspace_id,account_id,state,roles) VALUES(ps_uuid7(),w,NEW.id,'ACTIVE','{PROPRIETOR}');
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER personal_workspace AFTER INSERT ON domain_accounts FOR EACH ROW EXECUTE FUNCTION personal_workspace();
INSERT INTO workspaces(id,kind,account_id,name) SELECT ps_uuid7(),'PERSONAL',a.id,a.display_name FROM domain_accounts a;
INSERT INTO workspace_memberships(id,workspace_id,account_id,state,roles) SELECT ps_uuid7(),w.id,w.account_id,'ACTIVE','{PROPRIETOR}' FROM workspaces w WHERE w.kind='PERSONAL';

-- Versioned catalogue. Codes say what this platform supports, not what a
-- jurisdiction recognises; "regulated" means a verified credential is needed.
CREATE TABLE profession_catalogue (
    code text NOT NULL, version int NOT NULL, name text NOT NULL, regulated boolean NOT NULL, legacy_code text, active boolean NOT NULL DEFAULT true, effective_from timestamptz NOT NULL DEFAULT now(), changed_by text NOT NULL DEFAULT 'PLATFORM_BASELINE', reason text NOT NULL DEFAULT 'Initial catalogue', PRIMARY KEY (code,version));
CREATE TABLE service_catalogue (
    code text NOT NULL, version int NOT NULL, name text NOT NULL, professions text[] NOT NULL, regulated boolean NOT NULL, independent boolean NOT NULL DEFAULT false, requires_insurance boolean NOT NULL DEFAULT false, case_kind text, active boolean NOT NULL DEFAULT true,
    jurisdictions text[] NOT NULL DEFAULT '{}', effective_from timestamptz NOT NULL DEFAULT now(), changed_by text NOT NULL DEFAULT 'PLATFORM_BASELINE', reason text NOT NULL DEFAULT 'Initial catalogue', PRIMARY KEY (code,version));
CREATE TRIGGER profession_catalogue_fixed BEFORE UPDATE OR DELETE ON profession_catalogue FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
CREATE TRIGGER service_catalogue_fixed BEFORE UPDATE OR DELETE ON service_catalogue FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
CREATE VIEW current_professions AS SELECT DISTINCT ON (code) * FROM profession_catalogue WHERE effective_from<=now() ORDER BY code,version DESC;
CREATE VIEW current_services AS SELECT DISTINCT ON (code) * FROM service_catalogue WHERE effective_from<=now() ORDER BY code,version DESC;
INSERT INTO profession_catalogue(code,version,name,regulated,legacy_code) VALUES
 ('LAWYER',1,'Lawyer or conveyancer',true,'LAWYER'),('TITLE_SEARCH_SPECIALIST',1,'Land registry and title search specialist',true,NULL),('DUE_DILIGENCE_SPECIALIST',1,'Property due diligence specialist',true,NULL),
 ('SURVEYOR',1,'Registered land surveyor',true,'SURVEYOR'),('VALUER',1,'Estate surveyor, valuer or appraiser',true,'VALUER'),('INSPECTOR',1,'Building inspector',true,'INSPECTOR'),
 ('QUANTITY_SURVEYOR',1,'Quantity surveyor',true,'QUANTITY_SURVEYOR'),('ARCHITECT',1,'Architect',true,'ARCHITECT'),('ENGINEER',1,'Engineer (discipline as licensed)',true,'ENGINEER'),
 ('CIVIL_ENGINEER',1,'Civil engineer',true,NULL),('STRUCTURAL_ENGINEER',1,'Structural engineer',true,NULL),('MECHANICAL_ENGINEER',1,'Mechanical engineer',true,NULL),('ELECTRICAL_ENGINEER',1,'Electrical engineer',true,NULL),('GEOTECHNICAL_ENGINEER',1,'Geotechnical engineer',true,NULL),
 ('ENVIRONMENTAL_ASSESSOR',1,'Environmental assessor',true,NULL),('SAFETY_ASSESSOR',1,'Fire and building safety assessor',true,NULL),('ENERGY_ASSESSOR',1,'Energy and accessibility assessor',true,NULL),
 ('DEVELOPMENT_MONITOR',1,'Development and construction monitor',true,NULL),('AUDITOR',1,'Auditor',true,'AUDITOR'),('PRINCIPAL_CONTRACTOR',1,'Principal contractor',true,'PRINCIPAL_CONTRACTOR'),
 ('TOWN_PLANNER',1,'Town planner',true,NULL),('LANDSCAPE_ARCHITECT',1,'Landscape architect',true,NULL),('INTERIOR_DESIGNER',1,'Interior designer',false,NULL),('DOCUMENTATION_SPECIALIST',1,'Property documentation specialist',true,NULL),('TRAINER',1,'Professional trainer',false,NULL);
INSERT INTO service_catalogue(code,version,name,professions,regulated,independent,case_kind) VALUES
 ('CONVEYANCING',1,'Conveyancing and closing','{LAWYER}',true,false,'LEGAL'),('LEGAL_REVIEW',1,'Legal document review and opinion','{LAWYER}',true,false,'LEGAL'),('AGREEMENT_DRAFTING',1,'Agreement preparation','{LAWYER}',true,false,'LEGAL'),
 ('TITLE_SEARCH',1,'Title search and encumbrance review','{LAWYER,TITLE_SEARCH_SPECIALIST}',true,true,'TITLE'),('DUE_DILIGENCE',1,'Property due diligence','{LAWYER,DUE_DILIGENCE_SPECIALIST,DOCUMENTATION_SPECIALIST}',true,true,'TITLE'),
 ('LAND_SURVEY',1,'Land and boundary survey','{SURVEYOR}',true,true,'SURVEY'),('VALUATION',1,'Property valuation','{VALUER}',true,true,'VALUATION'),
 ('BUILDING_INSPECTION',1,'Property and building inspection','{INSPECTOR,STRUCTURAL_ENGINEER,CIVIL_ENGINEER,ENGINEER}',true,true,'INSPECTION'),
 ('QUANTITY_SURVEYING',1,'Quantity surveying and cost advice','{QUANTITY_SURVEYOR}',true,false,'COST'),('PAYMENT_CERTIFICATION',1,'Progress and payment certification','{QUANTITY_SURVEYOR,DEVELOPMENT_MONITOR,ENGINEER,CIVIL_ENGINEER}',true,true,'MONITORING'),
 ('DEVELOPMENT_MONITORING',1,'Development and construction monitoring','{DEVELOPMENT_MONITOR,QUANTITY_SURVEYOR,ENGINEER,CIVIL_ENGINEER,ARCHITECT}',true,true,'MONITORING'),
 ('ENVIRONMENTAL_ASSESSMENT',1,'Environmental, flood and contamination assessment','{ENVIRONMENTAL_ASSESSOR,GEOTECHNICAL_ENGINEER}',true,true,'ASSESSMENT'),('SAFETY_ASSESSMENT',1,'Fire and safety assessment','{SAFETY_ASSESSOR,INSPECTOR}',true,true,'ASSESSMENT'),
 ('STRUCTURAL_ASSESSMENT',1,'Structural assessment','{STRUCTURAL_ENGINEER,ENGINEER}',true,true,'ASSESSMENT'),('ENERGY_ACCESSIBILITY_ASSESSMENT',1,'Energy and accessibility assessment','{ENERGY_ASSESSOR,ARCHITECT}',true,true,'ASSESSMENT'),
 ('ARCHITECTURAL_DESIGN',1,'Architectural design','{ARCHITECT}',true,false,'DESIGN'),('STRUCTURAL_ENGINEERING',1,'Structural engineering','{STRUCTURAL_ENGINEER,ENGINEER}',true,false,'DESIGN'),('CIVIL_ENGINEERING',1,'Civil engineering','{CIVIL_ENGINEER,ENGINEER}',true,false,'DESIGN'),
 ('MEP_ENGINEERING',1,'Mechanical, electrical and plumbing engineering','{MECHANICAL_ENGINEER,ELECTRICAL_ENGINEER,ENGINEER}',true,false,'DESIGN'),('GEOTECHNICAL_ENGINEERING',1,'Geotechnical engineering','{GEOTECHNICAL_ENGINEER}',true,false,'DESIGN'),
 ('LANDSCAPE_DESIGN',1,'Landscape design','{LANDSCAPE_ARCHITECT,ARCHITECT}',true,false,'DESIGN'),('INTERIOR_DESIGN',1,'Interior design (no regulated sign-off)','{INTERIOR_DESIGNER,ARCHITECT}',false,false,'DESIGN'),
 ('PLANNING_PERMITS',1,'Town planning and permits','{TOWN_PLANNER,ARCHITECT}',true,false,'PLANNING'),('CONSTRUCTION_MANAGEMENT',1,'Principal contracting and construction management','{PRINCIPAL_CONTRACTOR}',true,false,NULL),
 ('PROPERTY_AUDIT',1,'Property and project audit','{AUDITOR}',true,true,NULL),('DOCUMENTATION',1,'Property documentation support','{DOCUMENTATION_SPECIALIST,LAWYER}',true,false,NULL),('TRAINING',1,'Professional training','{TRAINER,LAWYER,SURVEYOR,VALUER,INSPECTOR,QUANTITY_SURVEYOR,ARCHITECT,ENGINEER}',false,false,NULL),('CONSULTATION',1,'General property consultation (no regulated sign-off)','{INTERIOR_DESIGNER,TRAINER}',false,false,NULL);

CREATE TABLE credentials (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, account_id uuid NOT NULL REFERENCES domain_accounts(id), profession text NOT NULL, licence_number text NOT NULL CHECK (length(licence_number) BETWEEN 3 AND 100), issuing_body text NOT NULL DEFAULT '', jurisdiction text NOT NULL DEFAULT '',
    number_scope text NOT NULL DEFAULT 'PERSONAL' CHECK (number_scope IN ('PERSONAL','SHARED_FIRM')), qualifications text[] NOT NULL DEFAULT '{}', specialisations text[] NOT NULL DEFAULT '{}', practice_address text NOT NULL DEFAULT '', years_experience int, professional_references text[] NOT NULL DEFAULT '{}',
    issued_on date, state text NOT NULL CHECK (state IN ('DRAFT','SUBMITTED','UNDER_REVIEW','VERIFIED','REJECTED','EXPIRED','SUSPENDED','REVOKED')), evidence_version int NOT NULL DEFAULT 0, verification_id uuid, verification_subject uuid, verification_reference text, verified_at timestamptz, expires_at timestamptz,
    pending_submission uuid, legacy boolean NOT NULL DEFAULT false, quarantined boolean NOT NULL DEFAULT false, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), CHECK (state<>'VERIFIED' OR verification_id IS NOT NULL));
CREATE UNIQUE INDEX credentials_licence ON credentials (upper(issuing_body),jurisdiction,profession,upper(licence_number)) WHERE number_scope='PERSONAL' AND NOT quarantined AND state IN ('VERIFIED','SUSPENDED') AND issuing_body<>'';
CREATE UNIQUE INDEX credentials_account ON credentials (account_id,profession,jurisdiction) WHERE state<>'REVOKED';
CREATE INDEX credentials_expiry ON credentials (expires_at) WHERE state='VERIFIED';
CREATE TRIGGER credentials_guard BEFORE UPDATE OR DELETE ON credentials FOR EACH ROW EXECUTE FUNCTION domain_state_guard('DRAFT>SUBMITTED,DRAFT>UNDER_REVIEW,SUBMITTED>UNDER_REVIEW,UNDER_REVIEW>VERIFIED,UNDER_REVIEW>REJECTED,UNDER_REVIEW>EXPIRED,REJECTED>UNDER_REVIEW,EXPIRED>UNDER_REVIEW,EXPIRED>VERIFIED,VERIFIED>UNDER_REVIEW,VERIFIED>EXPIRED,VERIFIED>SUSPENDED,VERIFIED>REVOKED,EXPIRED>REVOKED,SUSPENDED>VERIFIED,SUSPENDED>EXPIRED,SUSPENDED>REVOKED');
CREATE TABLE credential_submissions (
    id uuid PRIMARY KEY, credential_id uuid NOT NULL REFERENCES credentials(id), account_id uuid NOT NULL REFERENCES domain_accounts(id), evidence_version int NOT NULL, details jsonb NOT NULL, media_ids uuid[] NOT NULL, digest text NOT NULL, verification_id uuid NOT NULL UNIQUE, verification_reference text NOT NULL,
    outcome text NOT NULL DEFAULT 'UNDER_REVIEW' CHECK (outcome IN ('UNDER_REVIEW','VERIFIED','REJECTED','EXPIRED')), decided_at timestamptz, created_at timestamptz NOT NULL DEFAULT now(), UNIQUE (credential_id,evidence_version));
CREATE TABLE credential_proofs (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, credential_id uuid NOT NULL REFERENCES credentials(id), account_id uuid NOT NULL REFERENCES domain_accounts(id), kind text NOT NULL CHECK (kind IN ('PROFESSIONAL_INDEMNITY','DISCIPLINARY_STATUS')), issuer text NOT NULL, reference text NOT NULL, media_id uuid NOT NULL, verification_id uuid NOT NULL UNIQUE, verification_reference text NOT NULL,
    state text NOT NULL CHECK (state IN ('UNDER_REVIEW','VERIFIED','REJECTED','EXPIRED')), expires_at timestamptz, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX credential_proofs_credential ON credential_proofs (credential_id,kind);
CREATE TABLE credential_conflicts (
    id uuid PRIMARY KEY, credential_id uuid NOT NULL REFERENCES credentials(id), other_credential_id uuid NOT NULL REFERENCES credentials(id), basis text NOT NULL, state text NOT NULL DEFAULT 'OPEN' CHECK (state IN ('OPEN','UPHELD','CLEARED')), decision_reference text, resolved_at timestamptz, created_at timestamptz NOT NULL DEFAULT now(), UNIQUE (credential_id,other_credential_id));

CREATE TABLE restrictions (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, scope text NOT NULL CHECK (scope IN ('ACCOUNT','CREDENTIAL','FIRM','LISTING')), target_id uuid NOT NULL, effect text NOT NULL CHECK (effect IN ('NO_NEW_WORK','NO_SIGNING','UNLISTED','FULL')), reason_code text NOT NULL, reason text NOT NULL,
    authority text NOT NULL CHECK (authority IN ('ADMIN','VERIFICATION','BUSINESS_OPERATIONS')), decision_reference text NOT NULL, decision_version int NOT NULL DEFAULT 1, expires_at timestamptz, state text NOT NULL CHECK (state IN ('ACTIVE','LIFTED')), lifted_reference text, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (authority,decision_reference,target_id));
CREATE INDEX restrictions_target ON restrictions (target_id) WHERE state='ACTIVE';
CREATE TRIGGER restrictions_guard BEFORE UPDATE OR DELETE ON restrictions FOR EACH ROW EXECUTE FUNCTION domain_state_guard('ACTIVE>LIFTED');

-- The original single profile stays the compatibility surface: every write to
-- it is mirrored into the credential with the same id. A licence that two
-- accounts claim is quarantined on the newer record, never merged.
-- +goose StatementBegin
CREATE FUNCTION mirror_profile_credential() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE s text := CASE NEW.state WHEN 'UNVERIFIED' THEN 'DRAFT' WHEN 'PENDING' THEN 'UNDER_REVIEW' ELSE NEW.state END; c credentials; other uuid;
BEGIN
  SELECT * INTO c FROM credentials WHERE id=NEW.id FOR UPDATE;
  IF NOT FOUND THEN
    INSERT INTO credentials(id,account_id,profession,licence_number,state,verification_id,verification_subject,verification_reference,verified_at,expires_at,legacy,created_at)
    VALUES(NEW.id,NEW.account_id,NEW.profession,NEW.license_number,s,NEW.verification_id,NEW.account_id,'professional:'||NEW.account_id,NEW.verified_at,NEW.expires_at,true,NEW.created_at);
  ELSIF (c.state,c.verification_id,c.expires_at) IS DISTINCT FROM (s,NEW.verification_id,NEW.expires_at) AND c.state NOT IN ('SUSPENDED','REVOKED') AND NEW.verification_id IS NOT NULL
        AND (NEW.verification_id IS DISTINCT FROM c.verification_id OR c.verification_subject=NEW.account_id) THEN
    UPDATE credentials SET state=s,verification_id=NEW.verification_id,verification_subject=NEW.account_id,verification_reference='professional:'||NEW.account_id,verified_at=NEW.verified_at,expires_at=NEW.expires_at,version=version+1,updated_at=now() WHERE id=NEW.id;
  END IF;
  IF s='VERIFIED' THEN
    SELECT id INTO other FROM credentials WHERE id<>NEW.id AND account_id<>NEW.account_id AND profession=NEW.profession AND upper(licence_number)=upper(NEW.license_number) AND state IN ('VERIFIED','SUSPENDED') AND number_scope='PERSONAL' ORDER BY created_at LIMIT 1;
    IF other IS NOT NULL AND NOT EXISTS(SELECT FROM credential_conflicts WHERE credential_id=NEW.id AND other_credential_id=other) THEN
      INSERT INTO credential_conflicts(id,credential_id,other_credential_id,basis) VALUES(ps_uuid7(),NEW.id,other,'SAME_PROFESSION_AND_LICENCE_NUMBER');
      UPDATE credentials SET quarantined=true,version=version+1,updated_at=now() WHERE id=NEW.id;
    END IF;
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER mirror_profile_credential AFTER INSERT OR UPDATE ON professional_profiles FOR EACH ROW EXECUTE FUNCTION mirror_profile_credential();
INSERT INTO credentials(id,account_id,profession,licence_number,state,verification_id,verification_subject,verification_reference,verified_at,expires_at,legacy,created_at)
 SELECT id,account_id,profession,license_number,CASE state WHEN 'UNVERIFIED' THEN 'DRAFT' WHEN 'PENDING' THEN 'UNDER_REVIEW' ELSE state END,verification_id,account_id,'professional:'||account_id,verified_at,expires_at,true,created_at FROM professional_profiles;
INSERT INTO credential_conflicts(id,credential_id,other_credential_id,basis)
 SELECT ps_uuid7(),n.id,o.id,'SAME_PROFESSION_AND_LICENCE_NUMBER' FROM credentials n JOIN LATERAL (SELECT id FROM credentials o WHERE o.id<>n.id AND o.account_id<>n.account_id AND o.profession=n.profession AND upper(o.licence_number)=upper(n.licence_number) AND o.state='VERIFIED' AND (o.created_at,o.id)<(n.created_at,n.id) ORDER BY o.created_at,o.id LIMIT 1) o ON true WHERE n.state='VERIFIED';
UPDATE credentials SET quarantined=true,version=version+1 WHERE id IN (SELECT credential_id FROM credential_conflicts);

-- Existing contractor companies become firms of their principal. Their KYB
-- outcome is never assumed: the firm starts UNDER_REVIEW or UNVERIFIED and is
-- settled by a Verification readback of the original case.
INSERT INTO firms(id,kind,legal_name,registration_number,registration_country,registered_address,representative_id,contractor_company_id,state,verification_id,verification_reference,dossier_digest,created_at)
 SELECT c.id,'PRINCIPAL_CONTRACTOR',c.registered_name,'UNSTATED-'||c.id,'ZZ','Not stated in the original record',c.principal,c.id,CASE WHEN c.verification_id IS NULL THEN 'UNVERIFIED' ELSE 'UNDER_REVIEW' END,c.verification_id,CASE WHEN c.verification_id IS NOT NULL THEN 'principal-company:'||c.dossier_digest END,c.dossier_digest,c.created_at FROM professional_contractor_companies c;
INSERT INTO workspaces(id,kind,firm_id,name) SELECT ps_uuid7(),'FIRM',f.id,f.legal_name FROM firms f;
INSERT INTO workspace_memberships(id,workspace_id,account_id,state,roles) SELECT ps_uuid7(),w.id,f.representative_id,'ACTIVE','{PROPRIETOR}' FROM workspaces w JOIN firms f ON f.id=w.firm_id;

-- Companies registered through the original route later get the same firm.
-- +goose StatementBegin
CREATE FUNCTION contractor_company_firm() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE w uuid := ps_uuid7();
BEGIN
  IF TG_OP='INSERT' THEN
    INSERT INTO firms(id,kind,legal_name,registration_number,registration_country,registered_address,representative_id,contractor_company_id,dossier_digest) VALUES(NEW.id,'PRINCIPAL_CONTRACTOR',NEW.registered_name,'UNSTATED-'||NEW.id,'ZZ','Not stated in the original record',NEW.principal,NEW.id,NEW.dossier_digest);
    INSERT INTO workspaces(id,kind,firm_id,name) VALUES(w,'FIRM',NEW.id,NEW.registered_name);
    INSERT INTO workspace_memberships(id,workspace_id,account_id,state,roles) VALUES(ps_uuid7(),w,NEW.principal,'ACTIVE','{PROPRIETOR}');
  ELSIF NEW.verification_id IS DISTINCT FROM OLD.verification_id THEN
    UPDATE firms SET state='UNDER_REVIEW',verification_id=NEW.verification_id,verification_reference='principal-company:'||NEW.dossier_digest,version=version+1,updated_at=now() WHERE contractor_company_id=NEW.id AND state IN ('UNVERIFIED','REJECTED','EXPIRED');
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER contractor_company_firm AFTER INSERT OR UPDATE ON professional_contractor_companies FOR EACH ROW EXECUTE FUNCTION contractor_company_firm();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS(SELECT FROM domain_accounts WHERE status NOT IN ('ACTIVE','SUSPENDED')) OR EXISTS(SELECT FROM firms WHERE contractor_company_id IS NULL) OR EXISTS(SELECT FROM credentials WHERE NOT legacy)
     OR EXISTS(SELECT FROM auth_factors) OR EXISTS(SELECT FROM restrictions) OR EXISTS(SELECT FROM firm_invitations) THEN
    RAISE EXCEPTION 'identity, firm or credential records exist; recover forward instead';
  END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER mirror_profile_credential ON professional_profiles;
DROP FUNCTION mirror_profile_credential();
DROP TRIGGER contractor_company_firm ON professional_contractor_companies;
DROP FUNCTION contractor_company_firm();
DROP TRIGGER personal_workspace ON domain_accounts;
DROP FUNCTION personal_workspace();
DROP TRIGGER account_status_guard ON domain_accounts;
DROP FUNCTION account_status_guard();
ALTER TABLE auth_sessions DROP COLUMN step_up_at, DROP COLUMN step_up_method, DROP COLUMN workspace_id, DROP COLUMN device_id, DROP COLUMN ip_hash, DROP COLUMN mfa_at;
DROP TABLE restrictions,credential_conflicts,credential_proofs,credential_submissions,credentials;
DROP VIEW current_services,current_professions;
DROP TABLE service_catalogue,profession_catalogue,notices,firm_dossiers,firm_invitations,workspace_memberships,workspaces,firm_units,firm_people,firms,account_security_events,auth_rate_events,auth_mfa_logins,auth_recovery_codes,auth_factors,auth_challenges,auth_devices;
ALTER TABLE domain_accounts DROP CONSTRAINT domain_accounts_status_check, ADD CONSTRAINT domain_accounts_status_check CHECK (status IN ('ACTIVE','SUSPENDED')), DROP COLUMN email_confirmed_at, DROP COLUMN locale, DROP COLUMN timezone;
DROP FUNCTION ps_uuid7();
