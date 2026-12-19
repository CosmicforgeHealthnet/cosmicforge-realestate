-- +goose Up
-- Owner work: platform-sourced Individual Owner maintenance requests
-- projected from maintenance.request.created/updated.v1. The owner service
-- is the authority for the request, quote selection and the job; an open
-- request (no assigned provider) is visible to every artisan, an assigned
-- request or warranty claim only to the named provider. The artisan's quotes
-- and job records are delivered to the owner as artisan.quote.submitted.v1 /
-- artisan.job.event_recorded.v1. Owner ids are references only.

CREATE TABLE owner_work_requests (
    id                      uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    owner_request_id        uuid        NOT NULL UNIQUE,
    property_id             uuid        NOT NULL,
    unit_id                 uuid,
    category                text        NOT NULL,
    priority                text        NOT NULL,
    title                   text        NOT NULL,
    description             text        NOT NULL DEFAULT '',
    status                  text        NOT NULL CHECK (status IN ('OPEN','TRIAGED','QUOTING','APPROVAL_PENDING','APPROVED','ASSIGNED','IN_PROGRESS','COMPLETION_REVIEW','COMPLETED','REWORK','CANCELLED','DISPUTED')),
    sourcing                text,
    city                    text        NOT NULL DEFAULT '',
    state_region            text        NOT NULL DEFAULT '',
    country_code            text        NOT NULL DEFAULT '',
    job_id                  uuid,
    selected_quote_id       uuid,
    provider_ref            uuid,
    warranty_of_request_id  uuid,
    owner_version           bigint      NOT NULL CHECK (owner_version > 0),
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX owner_work_requests_open ON owner_work_requests (status, created_at DESC) WHERE provider_ref IS NULL;
CREATE INDEX owner_work_requests_provider ON owner_work_requests (provider_ref, created_at DESC) WHERE provider_ref IS NOT NULL;
-- +goose StatementBegin
CREATE FUNCTION owner_work_requests_guard() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    IF TG_OP='DELETE' THEN RAISE EXCEPTION 'owner_work_requests are retained' USING ERRCODE='23514'; END IF;
    IF NEW.owner_version < OLD.owner_version THEN
        RAISE EXCEPTION 'owner request version cannot move backwards' USING ERRCODE='23514';
    END IF;
    IF NEW.owner_request_id <> OLD.owner_request_id THEN
        RAISE EXCEPTION 'owner request identity is immutable' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END;
$fn$;
-- +goose StatementEnd
CREATE TRIGGER owner_work_requests_guard BEFORE UPDATE OR DELETE ON owner_work_requests FOR EACH ROW EXECUTE FUNCTION owner_work_requests_guard();

CREATE TABLE owner_work_quotes (
    id                      uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    work_request_id         uuid        NOT NULL REFERENCES owner_work_requests(id),
    artisan_account_id      uuid        NOT NULL REFERENCES domain_accounts(id),
    provider_display_name   text        NOT NULL CHECK (length(provider_display_name) BETWEEN 1 AND 120),
    scope                   text        NOT NULL CHECK (length(scope) BETWEEN 1 AND 4000),
    amount_minor            bigint      NOT NULL CHECK (amount_minor > 0),
    currency                text        NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    earliest_start_at       timestamptz,
    valid_until             timestamptz,
    warranty_days           integer     NOT NULL DEFAULT 0 CHECK (warranty_days BETWEEN 0 AND 3650),
    evidence_media_ids      uuid[]      NOT NULL DEFAULT '{}' CHECK (cardinality(evidence_media_ids) <= 10),
    created_at              timestamptz NOT NULL DEFAULT now(),
    UNIQUE (work_request_id, artisan_account_id)
);

CREATE TABLE owner_job_events (
    id                      uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    work_request_id         uuid        NOT NULL REFERENCES owner_work_requests(id),
    job_id                  uuid        NOT NULL,
    artisan_account_id      uuid        NOT NULL REFERENCES domain_accounts(id),
    event_type              text        NOT NULL CHECK (event_type IN ('ATTENDED','PROGRESS','COMPLETION_SUBMITTED','INVOICE','PAYMENT_ACKNOWLEDGED','WITHDRAWN')),
    note                    text        CHECK (length(note) <= 2000),
    evidence_media_ids      uuid[]      NOT NULL DEFAULT '{}' CHECK (cardinality(evidence_media_ids) <= 20),
    amount_minor            bigint      CHECK (amount_minor > 0),
    occurred_at             timestamptz,
    external_job_ref        text        CHECK (length(external_job_ref) <= 128),
    created_at              timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX owner_job_events_request ON owner_job_events (work_request_id, created_at);
-- +goose StatementBegin
CREATE FUNCTION owner_work_append_only() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    RAISE EXCEPTION '% is append-only', TG_TABLE_NAME USING ERRCODE='23514';
END;
$fn$;
-- +goose StatementEnd
CREATE TRIGGER owner_work_quotes_immutable BEFORE UPDATE OR DELETE ON owner_work_quotes FOR EACH ROW EXECUTE FUNCTION owner_work_append_only();
CREATE TRIGGER owner_job_events_immutable BEFORE UPDATE OR DELETE ON owner_job_events FOR EACH ROW EXECUTE FUNCTION owner_work_append_only();

-- +goose Down
SELECT 1;
