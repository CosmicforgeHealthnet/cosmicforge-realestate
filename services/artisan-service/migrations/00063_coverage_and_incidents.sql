-- +goose Up
-- Each renewal or correction has its own immutable reference and signed proof.
CREATE TABLE provider_cover_versions(
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 role text NOT NULL CHECK(role IN ('VENDOR','ARTISAN')),
 category_case_id uuid NOT NULL REFERENCES provider_category_verification_cases(id),
 membership_id uuid REFERENCES provider_staff(id),
 subject_type text NOT NULL CHECK(subject_type IN ('USER','BUSINESS')),
 subject_id uuid NOT NULL,
 created_by uuid NOT NULL REFERENCES domain_accounts(id),
 kind text NOT NULL CHECK(kind IN ('PUBLIC_LIABILITY','EMPLOYEE','VEHICLE','EQUIPMENT','JOB','GOODS_IN_TRANSIT','PRODUCT','WORKMANSHIP')),
 starts_at timestamptz NOT NULL,
 ends_at timestamptz NOT NULL CHECK(ends_at>starts_at),
 terms jsonb NOT NULL,
 evidence uuid NOT NULL UNIQUE,
 reference text UNIQUE NOT NULL,
 verification_id uuid UNIQUE NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 CHECK((membership_id IS NOT NULL)=(kind='EMPLOYEE'))
);
CREATE INDEX provider_cover_scope ON provider_cover_versions(category_case_id,kind,membership_id,ends_at);
CREATE TRIGGER provider_cover_fixed BEFORE UPDATE OR DELETE ON provider_cover_versions FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TABLE provider_cover_checks(
 policy_id uuid PRIMARY KEY REFERENCES provider_cover_versions(id),
 version bigint NOT NULL DEFAULT 1,
 status text NOT NULL,
 valid_until timestamptz,
 checked_at timestamptz NOT NULL DEFAULT now(),
 next_check timestamptz NOT NULL DEFAULT now(),
 CHECK(status<>'VERIFIED' OR valid_until IS NOT NULL)
);
CREATE INDEX provider_cover_due ON provider_cover_checks(next_check);
-- Reporters need separate submissions even when the signal matches.
DROP INDEX provider_feedback_unique;
CREATE UNIQUE INDEX provider_feedback_unique ON provider_feedback(source_kind,source_id) WHERE kind='REVIEW';
CREATE UNIQUE INDEX provider_report_unique ON provider_feedback(source_kind,source_id,signal,author_role,author_ref) WHERE kind='REPORT' AND signal NOT IN ('ACCIDENT','INJURY','PROPERTY_DAMAGE','LOSS','UNSAFE_WORK');
CREATE TABLE provider_incidents(
 id uuid PRIMARY KEY REFERENCES provider_feedback(id),
 occurred_at timestamptz NOT NULL,
 membership_id uuid REFERENCES provider_staff(id),
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER provider_incident_fixed BEFORE UPDATE OR DELETE ON provider_incidents FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TABLE provider_insurance_claims(
 id uuid PRIMARY KEY,
 incident_id uuid NOT NULL REFERENCES provider_incidents(id),
 policy_id uuid NOT NULL REFERENCES provider_cover_versions(id),
 requested_remedy text NOT NULL CHECK(requested_remedy IN ('REPAIR','REPLACEMENT','INDEMNITY','INSPECTION')),
 state text NOT NULL DEFAULT 'OPEN' CHECK(state IN ('OPEN','EXTERNAL_ACTIVATION_PENDING','REFERRED','INSPECTION','REPAIR','REPLACEMENT','DECLINED','AWAITING_PAYMENT_CONFIRMATION')),
 version bigint NOT NULL DEFAULT 1,
 referral_digest text,
 decision_ref text UNIQUE,
 settlement_ref text,
 next_check timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(incident_id,policy_id)
);
CREATE INDEX provider_claim_due ON provider_insurance_claims(next_check) WHERE next_check IS NOT NULL;
CREATE TABLE provider_claim_history(
 claim_id uuid NOT NULL REFERENCES provider_insurance_claims(id),
 version bigint NOT NULL,
 action text NOT NULL,
 actor_id uuid,
 detail text NOT NULL,
 evidence uuid[] NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(claim_id,version)
);
CREATE TRIGGER provider_claim_history_fixed BEFORE UPDATE OR DELETE ON provider_claim_history FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TABLE provider_account_restrictions(
 id uuid PRIMARY KEY,
 case_id uuid NOT NULL,
 organisation_id uuid NOT NULL,
 account_id uuid NOT NULL REFERENCES domain_accounts(id),
 applied_at timestamptz NOT NULL DEFAULT now(),
 lifted_at timestamptz
);
CREATE UNIQUE INDEX provider_account_restriction ON provider_account_restrictions(account_id) WHERE lifted_at IS NULL;
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_account_restrictions) OR EXISTS(SELECT FROM provider_cover_versions) OR EXISTS(SELECT FROM provider_incidents) THEN RAISE EXCEPTION 'retain insurance and incident records'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE provider_account_restrictions,provider_claim_history,provider_insurance_claims,provider_incidents,provider_cover_checks,provider_cover_versions;
DROP INDEX provider_feedback_unique,provider_report_unique;
CREATE UNIQUE INDEX provider_feedback_unique ON provider_feedback(source_kind,source_id,kind,signal) WHERE kind IN ('REVIEW','REPORT');
