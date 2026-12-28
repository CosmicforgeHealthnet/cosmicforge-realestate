-- +goose Up
-- Staff permissions beside the roles: one person may be allowed or refused one
-- permission, for a reason and, if wanted, for a time.
CREATE TABLE staff_permissions (
    id          uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    account_id  uuid        NOT NULL REFERENCES domain_accounts(id),
    permission  text        NOT NULL CHECK (permission ~ '^[a-z]+\.[a-z]+$'),
    effect      text        NOT NULL CHECK (effect IN ('ALLOW','DENY','CLEAR')),
    reason      text        NOT NULL CHECK (length(reason) BETWEEN 5 AND 1000),
    decided_by  uuid        NOT NULL REFERENCES domain_accounts(id),
    decided_at  timestamptz NOT NULL DEFAULT now(),
    expires_at  timestamptz CHECK (expires_at > decided_at),
    CHECK (decided_by <> account_id)
);
CREATE INDEX staff_permissions_current ON staff_permissions (account_id, permission, id DESC);

-- Money operations that need a second person.
CREATE TABLE money_operations (
    id            uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    capability    text        NOT NULL,
    parameters    jsonb       NOT NULL CHECK (jsonb_typeof(parameters)='object'),
    body          jsonb       NOT NULL CHECK (jsonb_typeof(body)='object'),
    digest        text        NOT NULL CHECK (digest ~ '^[a-f0-9]{64}$'),
    reason        text        NOT NULL CHECK (length(reason) BETWEEN 5 AND 1000),
    approvals     integer     NOT NULL CHECK (approvals IN (1,2)),
    state         text        NOT NULL CHECK (state IN ('PROPOSED','APPROVED','DONE','REFUSED','REJECTED')),
    proposed_by   uuid        NOT NULL REFERENCES domain_accounts(id),
    rejected_by   uuid        REFERENCES domain_accounts(id),
    decision_note text        CHECK (length(decision_note) <= 1000),
    result        jsonb,
    expires_at    timestamptz NOT NULL,
    version       bigint      NOT NULL DEFAULT 1,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CHECK ((state='REJECTED') = (rejected_by IS NOT NULL)),
    CHECK (state NOT IN ('DONE','REFUSED') OR result IS NOT NULL)
);
CREATE INDEX money_operations_queue ON money_operations (state, id DESC);
CREATE TRIGGER money_operations_guard BEFORE UPDATE OR DELETE ON money_operations FOR EACH ROW
    EXECUTE FUNCTION domain_state_guard('PROPOSED>APPROVED,PROPOSED>REJECTED,APPROVED>DONE,APPROVED>REFUSED');
-- +goose StatementBegin
CREATE FUNCTION money_operations_fixed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (NEW.capability,NEW.parameters,NEW.body,NEW.digest,NEW.reason,NEW.approvals,NEW.proposed_by,NEW.expires_at) IS DISTINCT FROM
       (OLD.capability,OLD.parameters,OLD.body,OLD.digest,OLD.reason,OLD.approvals,OLD.proposed_by,OLD.expires_at) THEN
        RAISE EXCEPTION 'a proposed money operation cannot be changed' USING ERRCODE='23514';
    END IF;
    IF NEW.state='APPROVED' AND (SELECT count(*) FROM money_operation_approvals WHERE operation_id=NEW.id) < NEW.approvals THEN
        RAISE EXCEPTION 'a money operation needs its approvals' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER money_operations_fixed BEFORE UPDATE ON money_operations FOR EACH ROW EXECUTE FUNCTION money_operations_fixed();
CREATE TABLE money_operation_approvals (
    operation_id uuid        NOT NULL REFERENCES money_operations(id),
    approver_id  uuid        NOT NULL REFERENCES domain_accounts(id),
    digest       text        NOT NULL CHECK (digest ~ '^[a-f0-9]{64}$'),
    totp_step    bigint      NOT NULL CHECK (totp_step > 0),
    approved_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (operation_id, approver_id)
);
-- +goose StatementBegin
CREATE FUNCTION money_operation_approver() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (SELECT FROM money_operations o WHERE o.id=NEW.operation_id AND o.state='PROPOSED' AND o.digest=NEW.digest AND o.proposed_by<>NEW.approver_id) THEN
        RAISE EXCEPTION 'the proposer cannot approve a money operation' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER money_operation_approver BEFORE INSERT ON money_operation_approvals FOR EACH ROW EXECUTE FUNCTION money_operation_approver();

-- Investigations opened by staff.
CREATE TABLE investigations (
    id              uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    subject_service text        NOT NULL,
    subject_type    text        NOT NULL CHECK (subject_type ~ '^[a-z][a-z_]{2,40}$'),
    subject_id      uuid        NOT NULL,
    title           text        NOT NULL CHECK (length(title) BETWEEN 5 AND 200),
    severity        text        NOT NULL CHECK (severity IN ('LOW','MEDIUM','HIGH','CRITICAL')),
    state           text        NOT NULL CHECK (state IN ('OPEN','CONCLUDED')),
    outcome         text        CHECK (outcome IN ('CONFIRMED','UNFOUNDED','INCONCLUSIVE')),
    opened_by       uuid        NOT NULL REFERENCES domain_accounts(id),
    concluded_by    uuid        REFERENCES domain_accounts(id),
    version         bigint      NOT NULL DEFAULT 1,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CHECK ((state='CONCLUDED') = (outcome IS NOT NULL AND concluded_by IS NOT NULL))
);
CREATE INDEX investigations_queue ON investigations (state, id DESC);
CREATE INDEX investigations_subject ON investigations (subject_id);
CREATE TRIGGER investigations_guard BEFORE UPDATE OR DELETE ON investigations FOR EACH ROW EXECUTE FUNCTION domain_state_guard('OPEN>CONCLUDED');
CREATE TABLE investigation_entries (
    id               uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    investigation_id uuid        NOT NULL REFERENCES investigations(id),
    kind             text        NOT NULL CHECK (kind IN ('OPENED','NOTE','EVIDENCE','ACTION','CONCLUDED')),
    note             text        NOT NULL CHECK (length(note) BETWEEN 5 AND 5000),
    evidence_ids     uuid[]      NOT NULL DEFAULT '{}' CHECK (cardinality(evidence_ids) <= 50),
    written_by       uuid        NOT NULL REFERENCES domain_accounts(id),
    created_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX investigation_entries_order ON investigation_entries (investigation_id, id);

-- +goose StatementBegin
CREATE FUNCTION administration_history_fixed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION '% is append-only', TG_TABLE_NAME USING ERRCODE='23514'; END $$;
-- +goose StatementEnd
CREATE TRIGGER staff_permissions_fixed BEFORE UPDATE OR DELETE OR TRUNCATE ON staff_permissions FOR EACH STATEMENT EXECUTE FUNCTION administration_history_fixed();
CREATE TRIGGER money_operation_approvals_fixed BEFORE UPDATE OR DELETE OR TRUNCATE ON money_operation_approvals FOR EACH STATEMENT EXECUTE FUNCTION administration_history_fixed();
CREATE TRIGGER investigation_entries_fixed BEFORE UPDATE OR DELETE OR TRUNCATE ON investigation_entries FOR EACH STATEMENT EXECUTE FUNCTION administration_history_fixed();

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT FROM staff_permissions) OR EXISTS (SELECT FROM money_operations) OR EXISTS (SELECT FROM investigations) THEN
        RAISE EXCEPTION 'retain the history of administration';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE investigation_entries, investigations, money_operation_approvals, money_operations, staff_permissions;
DROP FUNCTION administration_history_fixed(), money_operation_approver(), money_operations_fixed();
