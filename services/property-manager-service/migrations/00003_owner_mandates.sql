-- +goose Up
-- Owner mandates: the manager's projection of Individual Owner manager
-- assignments (manager.assignment.created/updated/revoked.v1). The owner
-- service stays the authority for the assignment (status, capabilities,
-- limits, term, revocation); this service owns the manager's response and
-- the activity the manager records, both delivered back to the owner as
-- manager.mandate.responded.v1 / manager.activity.recorded.v1. Owner ids are
-- references only.

CREATE TABLE owner_mandates (
    id                      uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    owner_assignment_id     uuid        NOT NULL UNIQUE,
    property_id             uuid        NOT NULL,
    manager_account_id      uuid        NOT NULL REFERENCES domain_accounts(id),
    role_type               text        NOT NULL,
    capabilities            text[]      NOT NULL DEFAULT '{}',
    spend_limit_minor       bigint      NOT NULL DEFAULT 0,
    emergency_limit_minor   bigint      NOT NULL DEFAULT 0,
    currency                text        NOT NULL DEFAULT '',
    emergency_rule          text        NOT NULL DEFAULT '',
    permission_version      integer     NOT NULL DEFAULT 1,
    report_schedule         text        NOT NULL DEFAULT '',
    owner_status            text        NOT NULL CHECK (owner_status IN ('PROPOSED','ACCEPTED','ACTIVE','SUSPENDED','EXPIRING','REVOKED','EXPIRED','TERMINATED')),
    owner_reason_code       text,
    owner_version           bigint      NOT NULL CHECK (owner_version > 0),
    starts_at               timestamptz NOT NULL,
    ends_at                 timestamptz NOT NULL,
    response                text        CHECK (response IN ('ACCEPT','DECLINE')),
    responded_at            timestamptz,
    responded_by            uuid        REFERENCES domain_accounts(id),
    version                 bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now(),
    CHECK ((response IS NULL) = (responded_at IS NULL))
);
CREATE INDEX owner_mandates_manager ON owner_mandates (manager_account_id, created_at DESC);
-- +goose StatementBegin
CREATE FUNCTION owner_mandates_guard() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    IF TG_OP='DELETE' THEN RAISE EXCEPTION 'owner_mandates are retained' USING ERRCODE='23514'; END IF;
    IF OLD.response IS NOT NULL AND (NEW.response IS DISTINCT FROM OLD.response OR NEW.responded_at IS DISTINCT FROM OLD.responded_at) THEN
        RAISE EXCEPTION 'a mandate response is final' USING ERRCODE='23514';
    END IF;
    IF NEW.owner_version < OLD.owner_version THEN
        RAISE EXCEPTION 'owner assignment version cannot move backwards' USING ERRCODE='23514';
    END IF;
    IF NEW.owner_assignment_id <> OLD.owner_assignment_id OR NEW.manager_account_id <> OLD.manager_account_id THEN
        RAISE EXCEPTION 'owner mandate identity is immutable' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END;
$fn$;
-- +goose StatementEnd
CREATE TRIGGER owner_mandates_guard BEFORE UPDATE OR DELETE ON owner_mandates FOR EACH ROW EXECUTE FUNCTION owner_mandates_guard();

CREATE TABLE owner_mandate_activities (
    id                uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    mandate_id        uuid        NOT NULL REFERENCES owner_mandates(id),
    activity_type     text        NOT NULL CHECK (activity_type ~ '^[A-Z][A-Z0-9_]{1,63}$'),
    ref_type          text        CHECK (length(ref_type) <= 60),
    ref_id            uuid,
    summary           text        NOT NULL CHECK (length(summary) BETWEEN 1 AND 1000),
    created_by        uuid        NOT NULL REFERENCES domain_accounts(id),
    created_at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX owner_mandate_activities_mandate ON owner_mandate_activities (mandate_id, created_at);
-- +goose StatementBegin
CREATE FUNCTION owner_mandate_activities_append_only() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    RAISE EXCEPTION 'owner_mandate_activities is append-only' USING ERRCODE='23514';
END;
$fn$;
-- +goose StatementEnd
CREATE TRIGGER owner_mandate_activities_immutable BEFORE UPDATE OR DELETE ON owner_mandate_activities FOR EACH ROW EXECUTE FUNCTION owner_mandate_activities_append_only();

-- +goose Down
SELECT 1;
