-- +goose Up
-- PM-04 agreement amendments, termination and handover (spec §§6-7, J06).
-- An amendment re-prices the agreement on an amendment quote (units,
-- properties, add-on coverage, term or package within the same service) and
-- proposes a new immutable agreement version with a disclosed effective date
-- and proration. Both parties accept that exact version; the source then
-- changes its canonical assignments, and only after that readback does the
-- version become current (EFFECTIVE).
--
-- DRAFT → QUOTED → ACCEPTED_BY_PARTIES → PENDING_SOURCE → EFFECTIVE, with
-- REJECTED, EXPIRED and CANCELLED side states.

ALTER TABLE fee_quotes ADD COLUMN amends_agreement_id uuid REFERENCES management_agreements(id);

CREATE TABLE agreement_amendments (
    id                       uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    agreement_id             uuid        NOT NULL REFERENCES management_agreements(id),
    number                   integer     NOT NULL CHECK (number > 0),
    requested_by_party       text        NOT NULL CHECK (requested_by_party IN ('OWNER','MANAGER')),
    requested_by_domain      text        NOT NULL,
    requested_by_actor       uuid        NOT NULL,
    reason                   text        NOT NULL CHECK (length(reason) BETWEEN 3 AND 500),
    changes                  text[]      NOT NULL CHECK (cardinality(changes) > 0),
    base_version_id          uuid        NOT NULL REFERENCES agreement_versions(id),
    quote_id                 uuid        NOT NULL UNIQUE REFERENCES fee_quotes(id),
    proposed_version_id      uuid        NOT NULL UNIQUE REFERENCES agreement_versions(id),
    effective_on             date        NOT NULL,
    proration                jsonb       NOT NULL,
    added_property_ids       uuid[]      NOT NULL DEFAULT '{}',
    removed_property_ids     uuid[]      NOT NULL DEFAULT '{}',
    capacity_reservation_id  uuid        REFERENCES capacity_reservations(id),
    state                    text        NOT NULL DEFAULT 'QUOTED' CHECK (state IN ('DRAFT','QUOTED','ACCEPTED_BY_PARTIES','PENDING_SOURCE','EFFECTIVE','REJECTED','EXPIRED','CANCELLED')),
    state_reason             text,
    expires_at               timestamptz NOT NULL,
    effective_at             timestamptz,
    version                  bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at               timestamptz NOT NULL DEFAULT now(),
    updated_at               timestamptz NOT NULL DEFAULT now(),
    UNIQUE (agreement_id, number)
);
-- One amendment in flight per agreement.
CREATE UNIQUE INDEX agreement_amendments_open_uniq ON agreement_amendments (agreement_id)
    WHERE state IN ('DRAFT','QUOTED','ACCEPTED_BY_PARTIES','PENDING_SOURCE');
CREATE INDEX agreement_amendments_expiry_idx ON agreement_amendments (expires_at)
    WHERE state IN ('QUOTED','ACCEPTED_BY_PARTIES','PENDING_SOURCE');

CREATE TABLE amendment_status_history (
    id            uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    amendment_id  uuid        NOT NULL REFERENCES agreement_amendments(id),
    from_state    text,
    to_state      text        NOT NULL,
    reason        text,
    actor_domain  text,
    actor_id      uuid,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX amendment_status_history_idx ON amendment_status_history (amendment_id, created_at);
CREATE TRIGGER amendment_status_history_no_update BEFORE UPDATE OR DELETE ON amendment_status_history FOR EACH ROW EXECUTE FUNCTION append_only_guard();

-- Termination: the source ends the agreement at once (it is the authority);
-- a manager gives notice under the agreed notice period.
ALTER TABLE management_agreements
    ADD COLUMN termination_requested_by text CHECK (termination_requested_by IN ('OWNER','MANAGER','SOURCE_LIFECYCLE')),
    ADD COLUMN termination_reason       text,
    ADD COLUMN termination_effective_on date,
    ADD COLUMN terminated_at            timestamptz;
CREATE INDEX management_agreements_notice_idx ON management_agreements (termination_effective_on)
    WHERE termination_effective_on IS NOT NULL AND state IN ('ACTIVE','SUSPENDED');

-- Handover after termination: keys, documents, open tasks and balances. No
-- operational access during handover except explicit, time-bound residual
-- tasks (residual_until). Work items and completion arrive with PM-12.
CREATE TABLE handover_cases (
    id                  uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    agreement_id        uuid        NOT NULL UNIQUE REFERENCES management_agreements(id),
    appointment_id      uuid        NOT NULL REFERENCES appointment_requests(id),
    source              text        NOT NULL CHECK (source IN ('OWNER','BUSINESS')),
    source_party_id     uuid        NOT NULL,
    manager_owner_type  text        NOT NULL CHECK (manager_owner_type IN ('ACCOUNT','FIRM')),
    manager_owner_id    uuid        NOT NULL,
    state               text        NOT NULL DEFAULT 'OPEN' CHECK (state IN ('OPEN','COMPLETED','CANCELLED')),
    opened_by           text        NOT NULL CHECK (opened_by IN ('OWNER','MANAGER','SOURCE_LIFECYCLE')),
    reason              text        NOT NULL,
    items               jsonb       NOT NULL,
    residual_until      timestamptz,
    due_at              timestamptz NOT NULL,
    completed_at        timestamptz,
    version             bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX handover_cases_manager_idx ON handover_cases (manager_owner_type, manager_owner_id, created_at DESC);
CREATE INDEX handover_cases_party_idx ON handover_cases (source, source_party_id, created_at DESC);

-- +goose Down
DROP TABLE handover_cases;
DROP INDEX management_agreements_notice_idx;
ALTER TABLE management_agreements
    DROP COLUMN terminated_at,
    DROP COLUMN termination_effective_on,
    DROP COLUMN termination_reason,
    DROP COLUMN termination_requested_by;
DROP TRIGGER amendment_status_history_no_update ON amendment_status_history;
DROP TABLE amendment_status_history;
DROP TABLE agreement_amendments;
ALTER TABLE fee_quotes DROP COLUMN amends_agreement_id;
