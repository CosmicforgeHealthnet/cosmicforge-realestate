-- +goose Up
-- PM-04 priced quotes, appointments, digital agreements and source bindings
-- (spec §§6-7). The owner sees the manager's published price before
-- appointing; a quote locks the exact published version and computed total
-- and never changes. The manager accepts or declines at that price; there is
-- no counter-offer. Both parties accept the exact agreement version (digest).
-- The property source (Individual Owner or Business) stays the authority for
-- the canonical assignment; PM records the binding after source readback.

CREATE TABLE fee_quotes (
    id                     uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    source                 text        NOT NULL CHECK (source IN ('OWNER','BUSINESS')),
    source_party_id        uuid        NOT NULL,
    requested_by           uuid        NOT NULL,
    profile_id             uuid        NOT NULL REFERENCES manager_profiles(id),
    manager_owner_type     text        NOT NULL CHECK (manager_owner_type IN ('ACCOUNT','FIRM')),
    manager_owner_id       uuid        NOT NULL,
    package_id             uuid        NOT NULL REFERENCES service_packages(id),
    package_version_id     uuid        NOT NULL REFERENCES package_versions(id),
    price_book_id          uuid        NOT NULL REFERENCES price_books(id),
    price_book_version_id  uuid        NOT NULL REFERENCES price_book_versions(id),
    capacity_rule_id       uuid        NOT NULL REFERENCES capacity_rules(id),
    scope                  jsonb       NOT NULL,
    scope_digest           text        NOT NULL CHECK (scope_digest ~ '^[0-9a-f]{64}$'),
    unit_count             integer     NOT NULL CHECK (unit_count > 0),
    property_count         integer     NOT NULL CHECK (property_count > 0),
    addons                 jsonb       NOT NULL DEFAULT '[]'::jsonb,
    currency               text        NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    interval               text        NOT NULL,
    lines                  jsonb       NOT NULL,
    formula                text        NOT NULL,
    estimated              boolean     NOT NULL,
    gross_minor            bigint      NOT NULL CHECK (gross_minor >= 0),
    tax_minor              bigint      NOT NULL CHECK (tax_minor >= 0),
    total_minor            bigint      NOT NULL CHECK (total_minor >= 0),
    billing_start          date        NOT NULL,
    term_months            integer     NOT NULL CHECK (term_months BETWEEN 1 AND 120),
    state                  text        NOT NULL DEFAULT 'LOCKED' CHECK (state IN ('LOCKED','ACCEPTED','EXPIRED','CANCELLED')),
    expires_at             timestamptz NOT NULL,
    accepted_at            timestamptz,
    created_at             timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX fee_quotes_party_idx ON fee_quotes (source, source_party_id, created_at DESC);
CREATE INDEX fee_quotes_expiry_idx ON fee_quotes (expires_at) WHERE state = 'LOCKED';

-- +goose StatementBegin
-- A quote's inputs and totals never change; only its state moves on.
CREATE FUNCTION fee_quotes_immutable() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    IF TG_OP='DELETE' THEN RAISE EXCEPTION 'fee_quotes are retained' USING ERRCODE='23514'; END IF;
    IF (to_jsonb(NEW) - 'state' - 'accepted_at') <> (to_jsonb(OLD) - 'state' - 'accepted_at') THEN
        RAISE EXCEPTION 'fee quote amounts and inputs are immutable' USING ERRCODE='23514';
    END IF;
    IF OLD.state <> 'LOCKED' AND NEW.state <> OLD.state THEN
        RAISE EXCEPTION 'fee quote % is final', OLD.state USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END;
$fn$;
-- +goose StatementEnd
CREATE TRIGGER fee_quotes_immutable BEFORE UPDATE OR DELETE ON fee_quotes FOR EACH ROW EXECUTE FUNCTION fee_quotes_immutable();

CREATE TABLE appointment_requests (
    id                        uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    quote_id                  uuid        NOT NULL UNIQUE REFERENCES fee_quotes(id),
    source                    text        NOT NULL CHECK (source IN ('OWNER','BUSINESS')),
    source_party_id           uuid        NOT NULL,
    profile_id                uuid        NOT NULL REFERENCES manager_profiles(id),
    manager_owner_type        text        NOT NULL CHECK (manager_owner_type IN ('ACCOUNT','FIRM')),
    manager_owner_id          uuid        NOT NULL,
    state                     text        NOT NULL DEFAULT 'REQUESTED' CHECK (state IN ('REQUESTED','PENDING_SIGNATURE','PENDING_AUTHORITY','ACTIVE','DECLINED','EXPIRED','CANCELLED','REQUOTE_REQUIRED','SUSPENDED','REVOKED','TERMINATED')),
    capacity_reservation_id   uuid        REFERENCES capacity_reservations(id),
    expires_at                timestamptz NOT NULL,
    decided_by                uuid        REFERENCES domain_accounts(id),
    reason                    text,
    version                   bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at                timestamptz NOT NULL DEFAULT now(),
    updated_at                timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX appointment_requests_manager_idx ON appointment_requests (manager_owner_type, manager_owner_id, created_at DESC);
CREATE INDEX appointment_requests_expiry_idx ON appointment_requests (expires_at) WHERE state IN ('REQUESTED','PENDING_SIGNATURE');

CREATE TABLE appointment_status_history (
    id              uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    appointment_id  uuid        NOT NULL REFERENCES appointment_requests(id),
    from_state      text,
    to_state        text        NOT NULL,
    reason          text,
    actor_domain    text,
    actor_id        uuid,
    created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX appointment_status_history_idx ON appointment_status_history (appointment_id, created_at);

CREATE TABLE management_agreements (
    id                   uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    appointment_id       uuid        NOT NULL UNIQUE REFERENCES appointment_requests(id),
    source               text        NOT NULL CHECK (source IN ('OWNER','BUSINESS')),
    source_party_id      uuid        NOT NULL,
    manager_owner_type   text        NOT NULL CHECK (manager_owner_type IN ('ACCOUNT','FIRM')),
    manager_owner_id     uuid        NOT NULL,
    current_version_id   uuid,
    state                text        NOT NULL DEFAULT 'PENDING_SIGNATURES' CHECK (state IN ('PENDING_SIGNATURES','SIGNED','ACTIVE','SUSPENDED','TERMINATED','EXPIRED')),
    starts_on            date        NOT NULL,
    ends_on              date        NOT NULL,
    version              bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    CHECK (ends_on > starts_on)
);

-- Exact terms the parties accept; immutable.
CREATE TABLE agreement_versions (
    id            uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    agreement_id  uuid        NOT NULL REFERENCES management_agreements(id),
    number        integer     NOT NULL CHECK (number > 0),
    quote_id      uuid        NOT NULL REFERENCES fee_quotes(id),
    terms         jsonb       NOT NULL,
    digest        text        NOT NULL CHECK (digest ~ '^[0-9a-f]{64}$'),
    created_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (agreement_id, number)
);
ALTER TABLE management_agreements ADD CONSTRAINT management_agreements_version_fk FOREIGN KEY (current_version_id) REFERENCES agreement_versions(id);

-- In-app acceptance (not a qualified electronic signature).
CREATE TABLE agreement_acceptances (
    id                    uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    agreement_version_id  uuid        NOT NULL REFERENCES agreement_versions(id),
    party                 text        NOT NULL CHECK (party IN ('OWNER','MANAGER')),
    actor_domain          text        NOT NULL,
    actor_id              uuid        NOT NULL,
    digest                text        NOT NULL,
    method                text        NOT NULL DEFAULT 'IN_APP_ACCEPTANCE' CHECK (method IN ('IN_APP_ACCEPTANCE')),
    accepted_at           timestamptz NOT NULL DEFAULT now(),
    UNIQUE (agreement_version_id, party)
);

-- The source's canonical assignment(s) for an agreement.
CREATE TABLE source_assignment_bindings (
    id                     uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    agreement_id           uuid        NOT NULL REFERENCES management_agreements(id),
    source                 text        NOT NULL CHECK (source IN ('OWNER','BUSINESS')),
    source_assignment_id   uuid        NOT NULL,
    property_id            uuid        NOT NULL,
    permission_version     integer     NOT NULL DEFAULT 1,
    status                 text        NOT NULL,
    bound_at               timestamptz NOT NULL DEFAULT now(),
    last_readback_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (source, source_assignment_id)
);
CREATE INDEX source_assignment_bindings_agreement_idx ON source_assignment_bindings (agreement_id);

-- +goose StatementBegin
CREATE FUNCTION append_only_guard() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    RAISE EXCEPTION '% is append-only', TG_TABLE_NAME;
END;
$fn$;
-- +goose StatementEnd
CREATE TRIGGER appointment_status_history_no_update BEFORE UPDATE OR DELETE ON appointment_status_history FOR EACH ROW EXECUTE FUNCTION append_only_guard();
CREATE TRIGGER agreement_versions_no_update BEFORE UPDATE OR DELETE ON agreement_versions FOR EACH ROW EXECUTE FUNCTION append_only_guard();
CREATE TRIGGER agreement_acceptances_no_update BEFORE UPDATE OR DELETE ON agreement_acceptances FOR EACH ROW EXECUTE FUNCTION append_only_guard();

-- Legacy mandates (made before priced agreements) are flagged: they keep
-- only their historical permissions and carry no fee until an agreement.
ALTER TABLE mandates ADD COLUMN agreement_id uuid REFERENCES management_agreements(id);
ALTER TABLE owner_mandates ADD COLUMN agreement_id uuid REFERENCES management_agreements(id);

-- +goose Down
ALTER TABLE owner_mandates DROP COLUMN agreement_id;
ALTER TABLE mandates DROP COLUMN agreement_id;
DROP TRIGGER agreement_acceptances_no_update ON agreement_acceptances;
DROP TRIGGER agreement_versions_no_update ON agreement_versions;
DROP TRIGGER appointment_status_history_no_update ON appointment_status_history;
DROP FUNCTION append_only_guard();
DROP TABLE source_assignment_bindings;
DROP TABLE agreement_acceptances;
ALTER TABLE management_agreements DROP CONSTRAINT management_agreements_version_fk;
DROP TABLE agreement_versions;
DROP TABLE management_agreements;
DROP TABLE appointment_status_history;
DROP TABLE appointment_requests;
DROP TRIGGER fee_quotes_immutable ON fee_quotes;
DROP FUNCTION fee_quotes_immutable();
DROP TABLE fee_quotes;
