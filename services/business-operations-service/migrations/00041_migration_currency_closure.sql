-- +goose Up
-- Annex D.25 assisted legacy migration (guest/customer history, historical
-- stays, active/future reservations through the canonical reservation path,
-- folio/financial-history REFERENCES and obligation references) and Annex D.37
-- multi-currency DISPLAY conversion snapshots. Additive only.
--
-- Financial boundary: imported financial history is informational reference
-- data (financial_authority='INFORMATIONAL_ONLY'). Nothing here is a ledger
-- posting, collection, refund or settlement outcome; Payment Service remains
-- the only ledger/settlement/FX-execution authority. Display conversions never
-- change the transaction/settlement amount or currency.

CREATE TABLE migration_jobs (
 id uuid PRIMARY KEY CHECK(substring(id::text,15,1)='7'),organisation_id uuid NOT NULL REFERENCES organisations(id),property_id uuid NOT NULL,
 family text NOT NULL CHECK(family IN ('GUEST_HISTORY','RESERVATION_HISTORY','ACTIVE_RESERVATIONS','FOLIO_HISTORY_REFERENCES','OBLIGATION_REFERENCES')),
 source_system text NOT NULL CHECK(source_system~'^[A-Za-z0-9][A-Za-z0-9._-]{1,63}$'),format text NOT NULL CHECK(format IN ('JSON','CSV')),
 status text NOT NULL DEFAULT 'PREVIEW_READY' CHECK(status IN ('PREVIEW_READY','RUNNING','PAUSED','COMPLETED','COMPLETED_WITH_ERRORS','CANCELLED','ROLLED_BACK')),
 record_count integer NOT NULL CHECK(record_count BETWEEN 1 AND 1000),checkpoint integer NOT NULL DEFAULT 0 CHECK(checkpoint>=0),allow_partial boolean NOT NULL DEFAULT false,
 records_digest text NOT NULL CHECK(records_digest~'^[a-f0-9]{64}$'),approval_id uuid,
 actor_id uuid NOT NULL REFERENCES business_accounts(id),membership_id uuid NOT NULL,session_id uuid NOT NULL,
 lease_owner uuid,lease_expires_at timestamptz,attempts integer NOT NULL DEFAULT 0 CHECK(attempts>=0),last_error text NOT NULL DEFAULT '' CHECK(length(last_error)<=200),
 version bigint NOT NULL DEFAULT 1 CHECK(version>0),created_by uuid NOT NULL REFERENCES business_accounts(id),created_at timestamptz NOT NULL DEFAULT now(),updated_at timestamptz NOT NULL DEFAULT now(),completed_at timestamptz,
 FOREIGN KEY(organisation_id,property_id) REFERENCES properties(organisation_id,id),FOREIGN KEY(organisation_id,approval_id) REFERENCES approval_requests(organisation_id,id),
 CHECK(checkpoint<=record_count),UNIQUE(organisation_id,id)
);
CREATE INDEX migration_jobs_scope ON migration_jobs(organisation_id,property_id,created_at DESC,id DESC);
CREATE INDEX migration_jobs_runnable ON migration_jobs(status,updated_at,id) WHERE status='RUNNING';

CREATE TABLE migration_records (
 organisation_id uuid NOT NULL,job_id uuid NOT NULL,row_number integer NOT NULL CHECK(row_number BETWEEN 1 AND 1000),source_id text NOT NULL CHECK(length(source_id) BETWEEN 1 AND 200),
 payload jsonb NOT NULL CHECK(jsonb_typeof(payload)='object' AND octet_length(payload::text)<=8192),
 status text NOT NULL CHECK(status IN ('VALID','INVALID','DUPLICATE','ACCEPTED','REJECTED','ROLLED_BACK','ROLLBACK_BLOCKED')),
 target_type text CHECK(target_type IN ('guest_profile','reservation','migration_history_record')),target_id uuid,target_version bigint,
 error_code text NOT NULL DEFAULT '' CHECK(length(error_code)<=80),detail jsonb NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(detail)='object' AND octet_length(detail::text)<=4096),
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(job_id,row_number),FOREIGN KEY(organisation_id,job_id) REFERENCES migration_jobs(organisation_id,id),UNIQUE(job_id,source_id),
 CHECK((target_id IS NULL)=(target_type IS NULL))
);
CREATE INDEX migration_records_status ON migration_records(organisation_id,job_id,status);

-- Per-row errors are append-only evidence for the validation/reconciliation report.
CREATE TABLE migration_errors (
 id uuid PRIMARY KEY CHECK(substring(id::text,15,1)='7'),organisation_id uuid NOT NULL,job_id uuid NOT NULL,row_number integer NOT NULL,
 phase text NOT NULL CHECK(phase IN ('VALIDATION','EXECUTION','ROLLBACK')),code text NOT NULL CHECK(code~'^[A-Z][A-Z0-9_]{1,79}$'),field text NOT NULL DEFAULT '' CHECK(length(field)<=80),
 created_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(organisation_id,job_id) REFERENCES migration_jobs(organisation_id,id),FOREIGN KEY(job_id,row_number) REFERENCES migration_records(job_id,row_number),UNIQUE(organisation_id,id)
);
CREATE INDEX migration_errors_job ON migration_errors(organisation_id,job_id,row_number,created_at);
CREATE TRIGGER migration_errors_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON migration_errors FOR EACH STATEMENT EXECUTE FUNCTION business_immutable_history();

-- Source identity: (source system, source id) is unique per organisation and
-- import family, so re-imports are idempotent and concurrent jobs cannot both
-- create the same legacy record.
CREATE TABLE migration_source_keys (
 organisation_id uuid NOT NULL REFERENCES organisations(id),family text NOT NULL,source_system text NOT NULL,source_id text NOT NULL CHECK(length(source_id) BETWEEN 1 AND 200),
 property_id uuid NOT NULL,job_id uuid NOT NULL,row_number integer NOT NULL,target_type text NOT NULL,target_id uuid NOT NULL,rolled_back_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(),updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(organisation_id,family,source_system,source_id),FOREIGN KEY(organisation_id,job_id) REFERENCES migration_jobs(organisation_id,id),FOREIGN KEY(organisation_id,property_id) REFERENCES properties(organisation_id,id)
);
CREATE INDEX migration_source_keys_target ON migration_source_keys(organisation_id,target_type,target_id);

-- Read-only legacy history: past stays, folio/financial history references and
-- obligation/contract references. Never inventory, never a ledger posting.
CREATE TABLE migration_history_records (
 id uuid PRIMARY KEY CHECK(substring(id::text,15,1)='7'),organisation_id uuid NOT NULL,property_id uuid NOT NULL,job_id uuid NOT NULL,row_number integer NOT NULL,
 family text NOT NULL CHECK(family IN ('RESERVATION_HISTORY','FOLIO_HISTORY_REFERENCES','OBLIGATION_REFERENCES')),
 source_system text NOT NULL,source_id text NOT NULL CHECK(length(source_id) BETWEEN 1 AND 200),kind text NOT NULL CHECK(kind~'^[A-Z][A-Z_]{1,39}$'),
 guest_id uuid,linked_record_id uuid,linked_reservation_id uuid,date_from date,date_to date,occurred_on date,
 reference_amount_minor bigint CHECK(reference_amount_minor IS NULL OR reference_amount_minor BETWEEN 0 AND 1000000000000000),currency text CHECK(currency IS NULL OR currency~'^[A-Z]{3}$'),
 external_reference text NOT NULL DEFAULT '' CHECK(length(external_reference)<=200),counterparty_reference text NOT NULL DEFAULT '' CHECK(length(counterparty_reference)<=200),
 attributes jsonb NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(attributes)='object' AND octet_length(attributes::text)<=4096),
 financial_authority text NOT NULL DEFAULT 'INFORMATIONAL_ONLY' CHECK(financial_authority='INFORMATIONAL_ONLY'),
 created_by uuid NOT NULL REFERENCES business_accounts(id),created_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(organisation_id,property_id) REFERENCES properties(organisation_id,id),FOREIGN KEY(organisation_id,job_id) REFERENCES migration_jobs(organisation_id,id),
 FOREIGN KEY(organisation_id,guest_id) REFERENCES guest_profiles(organisation_id,id),FOREIGN KEY(organisation_id,linked_record_id) REFERENCES migration_history_records(organisation_id,id),
 FOREIGN KEY(organisation_id,linked_reservation_id) REFERENCES reservations(organisation_id,id),
 CHECK((reference_amount_minor IS NULL)=(currency IS NULL)),CHECK(date_to IS NULL OR date_from IS NULL OR date_to>date_from),
 UNIQUE(organisation_id,id),UNIQUE(organisation_id,family,source_system,source_id)
);
CREATE INDEX migration_history_scope ON migration_history_records(organisation_id,property_id,family,occurred_on,id);
CREATE INDEX migration_history_guest ON migration_history_records(organisation_id,guest_id) WHERE guest_id IS NOT NULL;
-- +goose StatementBegin
CREATE FUNCTION business_migration_history_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='UPDATE' THEN RAISE EXCEPTION 'Imported legacy history is read-only' USING ERRCODE='42501'; END IF;
 IF coalesce(current_setting('business.migration_rollback',true),'')<>'on' THEN RAISE EXCEPTION 'Imported legacy history is removed only by an audited migration rollback' USING ERRCODE='42501'; END IF;
 RETURN OLD;
END $$;
-- +goose StatementEnd
CREATE TRIGGER migration_history_records_guard BEFORE UPDATE OR DELETE ON migration_history_records FOR EACH ROW EXECUTE FUNCTION business_migration_history_guard();
CREATE TRIGGER migration_history_records_no_truncate BEFORE TRUNCATE ON migration_history_records FOR EACH STATEMENT EXECUTE FUNCTION business_immutable_history();

-- D.37: which display currencies a transaction-currency policy permits and
-- what happens when no active, unexpired, source-backed DISPLAY rate exists.
ALTER TABLE currency_policies ADD COLUMN display_currencies text[] NOT NULL DEFAULT '{}' CHECK(cardinality(display_currencies)<=20 AND array_to_string(display_currencies,',')~'^([A-Z]{3}(,[A-Z]{3})*)?$');
ALTER TABLE currency_policies ADD COLUMN display_fallback text NOT NULL DEFAULT 'REJECT' CHECK(display_fallback IN ('REJECT','TRANSACTION_CURRENCY'));
ALTER TABLE currency_policies ADD COLUMN display_rounding text NOT NULL DEFAULT 'HALF_EVEN' CHECK(display_rounding IN ('HALF_EVEN','HALF_AWAY_FROM_ZERO'));

-- Immutable copy of the display conversion an accepted reservation room was
-- quoted with. Later rate changes never rewrite it.
CREATE TABLE reservation_display_conversions (
 id uuid PRIMARY KEY CHECK(substring(id::text,15,1)='7'),organisation_id uuid NOT NULL,property_id uuid NOT NULL,reservation_id uuid NOT NULL,room_id uuid NOT NULL,quote_id uuid NOT NULL,
 transaction_currency text NOT NULL CHECK(transaction_currency~'^[A-Z]{3}$'),transaction_amount_minor bigint NOT NULL CHECK(transaction_amount_minor>=0),
 display_currency text NOT NULL CHECK(display_currency~'^[A-Z]{3}$'),display_amount_minor bigint NOT NULL CHECK(display_amount_minor>=0),
 rate text NOT NULL CHECK(rate~'^[0-9]{1,12}(\.[0-9]{1,12})?$'),fx_rate_ref_id uuid NOT NULL,source_reference text NOT NULL CHECK(length(source_reference) BETWEEN 3 AND 300),
 rate_as_of timestamptz NOT NULL,rate_expires_at timestamptz NOT NULL,rounding text NOT NULL CHECK(rounding IN ('HALF_EVEN','HALF_AWAY_FROM_ZERO')),snapshot jsonb NOT NULL CHECK(jsonb_typeof(snapshot)='object'),
 accepted_at timestamptz NOT NULL,created_by uuid REFERENCES business_accounts(id),created_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(organisation_id,property_id,reservation_id) REFERENCES reservations(organisation_id,property_id,id),FOREIGN KEY(organisation_id,fx_rate_ref_id) REFERENCES fx_rate_refs(organisation_id,id),
 CHECK(transaction_currency<>display_currency),UNIQUE(organisation_id,id),UNIQUE(organisation_id,room_id)
);
CREATE INDEX reservation_display_conversions_accepted ON reservation_display_conversions(organisation_id,accepted_at,id);
CREATE TRIGGER reservation_display_conversions_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON reservation_display_conversions FOR EACH STATEMENT EXECUTE FUNCTION business_immutable_history();

-- D.25 record continuity: every applied identity change (name, beneficial
-- owner, representative, registered address, merger/acquisition) is an
-- append-only fact with its Verification reference and approval.
CREATE TABLE organisation_identity_history (
 id uuid PRIMARY KEY CHECK(substring(id::text,15,1)='7'),organisation_id uuid NOT NULL REFERENCES organisations(id),change_case_id uuid NOT NULL,
 kind text NOT NULL CHECK(kind IN ('NAME_CHANGE','BENEFICIAL_OWNER_CHANGE','REPRESENTATIVE_CHANGE','MERGER','ACQUISITION','REGISTERED_ADDRESS_CHANGE')),
 previous_value text NOT NULL DEFAULT '' CHECK(length(previous_value)<=300),new_value text NOT NULL CHECK(length(new_value) BETWEEN 1 AND 300),
 counterparty_organisation_reference text NOT NULL DEFAULT '' CHECK(length(counterparty_organisation_reference)<=300),continuity jsonb NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(continuity)='object'),
 verification_reference text NOT NULL CHECK(length(verification_reference) BETWEEN 3 AND 300),approval_id uuid NOT NULL,applied_by uuid NOT NULL REFERENCES business_accounts(id),applied_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(organisation_id,change_case_id) REFERENCES organisation_change_cases(organisation_id,id),FOREIGN KEY(organisation_id,approval_id) REFERENCES approval_requests(organisation_id,id),
 UNIQUE(organisation_id,id),UNIQUE(organisation_id,change_case_id)
);
CREATE INDEX organisation_identity_history_scope ON organisation_identity_history(organisation_id,applied_at DESC,id DESC);
CREATE TRIGGER organisation_identity_history_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON organisation_identity_history FOR EACH STATEMENT EXECUTE FUNCTION business_immutable_history();

-- +goose Down
SELECT 1;
