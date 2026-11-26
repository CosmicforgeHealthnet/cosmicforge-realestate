-- +goose Up
-- Admin financial-policy authoring for the Payment Service. Admin owns the
-- governed authoring workflow (drafts, maker-checker approval with TOTP
-- step-up, activation and revocation requests); the Payment Service remains
-- the sole authority that records, applies and enforces financial policy.
-- Admin never writes Payment's database: every effect is a signed Payment
-- API call followed by an authoritative Payment readback, and a version is
-- shown ACTIVE / SUPERSEDED / REVOKED only after that readback confirms it.
-- The Admin version id is the Payment policy_id, so a retried activation is
-- idempotent in Payment (identical replay of the same policy_id).

CREATE TABLE financial_policy_versions (
    id                        uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    policy_key                text        NOT NULL CHECK (policy_key ~ '^[A-Z][A-Z0-9_]{1,63}$'),
    jurisdiction              text        NOT NULL CHECK (jurisdiction ~ '^[A-Z]{2}(-[A-Za-z0-9]{1,16})?$'),
    currency                  text        NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    contract_type             text        NOT NULL CHECK (contract_type ~ '^[A-Z][A-Z0-9_]{1,63}$'),
    product                   text        NOT NULL CHECK (product ~ '^[A-Z][A-Z0-9_]{1,63}$'),
    version_label             text        NOT NULL CHECK (length(version_label) BETWEEN 1 AND 64),
    effective_from            timestamptz NOT NULL,
    effective_until           timestamptz,
    -- Full Payment policy terms (refs, conditions, evidence services,
    -- schedules, thresholds, commission); validated before every write.
    terms                     jsonb       NOT NULL,
    content_digest            text        NOT NULL CHECK (content_digest ~ '^[0-9a-f]{64}$'),
    state                     text        NOT NULL CHECK (state IN ('DRAFT','PENDING_APPROVAL','REJECTED','APPROVED','ACTIVATION_PENDING_READBACK','ACTIVE','ACTIVATION_FAILED','SUPERSEDED','REVOCATION_PENDING_APPROVAL','REVOCATION_PENDING_READBACK','REVOKED')),
    created_by                uuid        NOT NULL REFERENCES domain_accounts(id),
    last_edited_by            uuid        NOT NULL REFERENCES domain_accounts(id),
    submitted_by              uuid        REFERENCES domain_accounts(id),
    submitted_version         bigint,
    approval_id               uuid,
    approved_by               uuid        REFERENCES domain_accounts(id),
    decided_at                timestamptz,
    decision_rationale        text        CHECK (decision_rationale IS NULL OR length(decision_rationale) <= 4000),
    -- Activation: the exact Payment payload is frozen before the first call
    -- so every retry (API, concurrent approver or worker sweep) is identical.
    supersedes_id             uuid        REFERENCES financial_policy_versions(id),
    activation_payload        jsonb,
    activation_started_at     timestamptz,
    activation_attempts       integer     NOT NULL DEFAULT 0 CHECK (activation_attempts >= 0),
    last_payment_error        text,
    activated_at              timestamptz,
    superseded_by             uuid        REFERENCES financial_policy_versions(id),
    superseded_effective_at   timestamptz,
    -- Revocation (Payment deactivation) under its own maker-checker.
    revocation_requested_by   uuid        REFERENCES domain_accounts(id),
    revocation_reason         text        CHECK (revocation_reason IS NULL OR length(revocation_reason) BETWEEN 10 AND 1000),
    revocation_requested_at   timestamptz,
    revocation_requested_effective_at timestamptz,
    revocation_approval_id    uuid,
    revocation_approved_by    uuid        REFERENCES domain_accounts(id),
    revocation_decision_id    uuid,
    revocation_effective_at   timestamptz,
    revoked_at                timestamptz,
    last_actor                uuid,
    version                   bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at                timestamptz NOT NULL DEFAULT now(),
    updated_at                timestamptz NOT NULL DEFAULT now(),
    CHECK (effective_until IS NULL OR effective_until > effective_from),
    -- Maker-checker as database invariants.
    CHECK (approved_by IS NULL OR (approved_by <> created_by AND approved_by <> last_edited_by AND approved_by <> submitted_by)),
    CHECK (revocation_approved_by IS NULL OR revocation_approved_by <> revocation_requested_by),
    CHECK (state NOT IN ('APPROVED','ACTIVATION_PENDING_READBACK','ACTIVE','ACTIVATION_FAILED','SUPERSEDED','REVOCATION_PENDING_APPROVAL','REVOCATION_PENDING_READBACK','REVOKED') OR (approved_by IS NOT NULL AND approval_id IS NOT NULL AND submitted_by IS NOT NULL)),
    CHECK (state NOT IN ('ACTIVATION_PENDING_READBACK','ACTIVE','SUPERSEDED','REVOCATION_PENDING_APPROVAL','REVOCATION_PENDING_READBACK','REVOKED') OR activation_payload IS NOT NULL),
    CHECK (state NOT IN ('ACTIVE','SUPERSEDED','REVOCATION_PENDING_APPROVAL','REVOCATION_PENDING_READBACK','REVOKED') OR activated_at IS NOT NULL),
    CHECK (state NOT IN ('REVOCATION_PENDING_READBACK','REVOKED') OR (revocation_approved_by IS NOT NULL AND revocation_decision_id IS NOT NULL AND revocation_effective_at IS NOT NULL)),
    CHECK (state <> 'REVOKED' OR revoked_at IS NOT NULL),
    CHECK (state <> 'SUPERSEDED' OR superseded_by IS NOT NULL),
    UNIQUE (policy_key, version_label, jurisdiction, contract_type, product)
);
-- One live (Payment-active) version and one in-flight activation per scope.
CREATE UNIQUE INDEX financial_policy_one_live ON financial_policy_versions (policy_key, jurisdiction, currency, contract_type, product)
    WHERE state IN ('ACTIVE','REVOCATION_PENDING_APPROVAL','REVOCATION_PENDING_READBACK');
CREATE UNIQUE INDEX financial_policy_one_activation ON financial_policy_versions (policy_key, jurisdiction, currency, contract_type, product)
    WHERE state = 'ACTIVATION_PENDING_READBACK';
CREATE INDEX financial_policy_pending_readback ON financial_policy_versions (updated_at)
    WHERE state IN ('ACTIVATION_PENDING_READBACK','REVOCATION_PENDING_READBACK');
CREATE INDEX financial_policy_queue ON financial_policy_versions (state, policy_key, created_at);
CREATE TRIGGER financial_policy_versions_guard BEFORE UPDATE OR DELETE ON financial_policy_versions FOR EACH ROW
    EXECUTE FUNCTION domain_state_guard('DRAFT>PENDING_APPROVAL,PENDING_APPROVAL>APPROVED,PENDING_APPROVAL>REJECTED,APPROVED>ACTIVATION_PENDING_READBACK,ACTIVATION_PENDING_READBACK>ACTIVE,ACTIVATION_PENDING_READBACK>ACTIVATION_FAILED,ACTIVE>SUPERSEDED,ACTIVE>REVOCATION_PENDING_APPROVAL,REVOCATION_PENDING_APPROVAL>ACTIVE,REVOCATION_PENDING_APPROVAL>SUPERSEDED,REVOCATION_PENDING_APPROVAL>REVOCATION_PENDING_READBACK,REVOCATION_PENDING_READBACK>REVOKED');

-- +goose StatementBegin
-- Content is immutable once submitted: only DRAFT rows may change terms.
CREATE FUNCTION financial_policy_content_frozen() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    IF OLD.state <> 'DRAFT' AND (NEW.policy_key, NEW.jurisdiction, NEW.currency, NEW.contract_type, NEW.product, NEW.version_label, NEW.effective_from, NEW.effective_until, NEW.terms, NEW.content_digest, NEW.created_by, NEW.last_edited_by)
        IS DISTINCT FROM (OLD.policy_key, OLD.jurisdiction, OLD.currency, OLD.contract_type, OLD.product, OLD.version_label, OLD.effective_from, OLD.effective_until, OLD.terms, OLD.content_digest, OLD.created_by, OLD.last_edited_by) THEN
        RAISE EXCEPTION 'financial policy content is immutable once submitted' USING ERRCODE='23514';
    END IF;
    IF OLD.activation_payload IS NOT NULL AND NEW.activation_payload IS DISTINCT FROM OLD.activation_payload THEN
        RAISE EXCEPTION 'frozen activation payload is immutable' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END;
$fn$;
-- +goose StatementEnd
CREATE TRIGGER financial_policy_versions_frozen BEFORE UPDATE ON financial_policy_versions FOR EACH ROW EXECUTE FUNCTION financial_policy_content_frozen();

-- Maker-checker decisions, each bound to the exact row version and content
-- digest the approver reviewed and to the consumed TOTP step. Append-only.
CREATE TABLE financial_policy_approvals (
    id               uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    policy_version_id uuid       NOT NULL REFERENCES financial_policy_versions(id),
    action           text        NOT NULL CHECK (action IN ('ACTIVATE','REVOKE')),
    decision         text        NOT NULL CHECK (decision IN ('APPROVED','REJECTED')),
    decided_by       uuid        NOT NULL REFERENCES domain_accounts(id),
    maker_id         uuid        NOT NULL REFERENCES domain_accounts(id),
    row_version      bigint      NOT NULL CHECK (row_version > 0),
    content_digest   text        NOT NULL,
    mfa_step         bigint,
    rationale        text        NOT NULL CHECK (length(rationale) BETWEEN 10 AND 4000),
    created_at       timestamptz NOT NULL DEFAULT now(),
    CHECK (decided_by <> maker_id),
    CHECK (decision <> 'APPROVED' OR mfa_step IS NOT NULL)
);
CREATE UNIQUE INDEX financial_policy_one_approval ON financial_policy_approvals (policy_version_id, action) WHERE decision = 'APPROVED';

-- Immutable history: every insert/update of a version is captured with its
-- full row image by trigger (cannot be bypassed by application code).
CREATE TABLE financial_policy_history (
    id                bigserial PRIMARY KEY,
    policy_version_id uuid        NOT NULL,
    row_version       bigint      NOT NULL,
    from_state        text,
    to_state          text        NOT NULL,
    actor_id          uuid,
    snapshot          jsonb       NOT NULL,
    occurred_at       timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX financial_policy_history_version ON financial_policy_history (policy_version_id, id);

-- +goose StatementBegin
CREATE FUNCTION financial_policy_history_record() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    INSERT INTO financial_policy_history(policy_version_id,row_version,from_state,to_state,actor_id,snapshot)
    VALUES (NEW.id, NEW.version, CASE WHEN TG_OP='UPDATE' THEN OLD.state END, NEW.state, NEW.last_actor, to_jsonb(NEW));
    RETURN NULL;
END;
$fn$;
CREATE FUNCTION financial_policy_append_only() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    RAISE EXCEPTION '% is append-only', TG_TABLE_NAME USING ERRCODE='23514';
END;
$fn$;
-- +goose StatementEnd
CREATE TRIGGER financial_policy_versions_history AFTER INSERT OR UPDATE ON financial_policy_versions FOR EACH ROW EXECUTE FUNCTION financial_policy_history_record();
CREATE TRIGGER financial_policy_history_immutable BEFORE UPDATE OR DELETE ON financial_policy_history FOR EACH ROW EXECUTE FUNCTION financial_policy_append_only();
CREATE TRIGGER financial_policy_approvals_immutable BEFORE UPDATE OR DELETE ON financial_policy_approvals FOR EACH ROW EXECUTE FUNCTION financial_policy_append_only();
CREATE TRIGGER financial_policy_history_no_truncate BEFORE TRUNCATE ON financial_policy_history FOR EACH STATEMENT EXECUTE FUNCTION financial_policy_append_only();
CREATE TRIGGER financial_policy_approvals_no_truncate BEFORE TRUNCATE ON financial_policy_approvals FOR EACH STATEMENT EXECUTE FUNCTION financial_policy_append_only();

-- +goose Down
SELECT 1;
