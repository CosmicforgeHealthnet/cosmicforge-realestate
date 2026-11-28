-- +goose Up
-- PM-12 workspace safety (spec §§4, 16): handover work after termination,
-- key custody (references only, never raw secrets), privacy requests with
-- legal holds, account closure checks, preferences and insurance incidents
-- (no fabricated insurer outcomes).

CREATE TABLE handover_events (
    id                uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    handover_case_id  uuid        NOT NULL REFERENCES handover_cases(id),
    kind              text        NOT NULL CHECK (kind IN ('ITEM_DONE','ITEM_NOT_APPLICABLE','RESIDUAL_GRANTED','COMPLETED')),
    item              text,
    note              text        CHECK (note IS NULL OR length(note) <= 1000),
    evidence_media    uuid[]      NOT NULL DEFAULT '{}',
    actor_id          uuid        NOT NULL,
    created_at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX handover_events_case_idx ON handover_events (handover_case_id, created_at);
CREATE TRIGGER handover_events_no_update BEFORE UPDATE OR DELETE ON handover_events FOR EACH ROW EXECUTE FUNCTION append_only_guard();

-- Keys, access cards, lockbox and smart-access grants are controlled
-- references; a code or secret is never stored.
CREATE TABLE key_references (
    id                uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    mandate_source    text        NOT NULL CHECK (mandate_source IN ('OWNER','BUSINESS')),
    mandate_id        uuid        NOT NULL,
    property_id       uuid        NOT NULL,
    kind              text        NOT NULL CHECK (kind IN ('PHYSICAL_KEY','ACCESS_CARD','LOCKBOX','SMART_ACCESS_GRANT','REMOTE_CONTROL')),
    label             text        NOT NULL CHECK (length(label) BETWEEN 2 AND 120),
    external_ref      text        CHECK (external_ref IS NULL OR length(external_ref) <= 200),
    custodian_id      uuid        REFERENCES domain_accounts(id),
    state             text        NOT NULL DEFAULT 'IN_CUSTODY' CHECK (state IN ('IN_CUSTODY','RETURNED','LOST','COMPROMISED')),
    version           bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_by        uuid        NOT NULL REFERENCES domain_accounts(id),
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX key_references_mandate_idx ON key_references (mandate_source, mandate_id);

CREATE TABLE key_custody_events (
    id             uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    key_id         uuid        NOT NULL REFERENCES key_references(id),
    kind           text        NOT NULL CHECK (kind IN ('RECEIVED','TRANSFERRED','RETURNED','LOST','COMPROMISED')),
    from_account   uuid,
    to_account     uuid,
    note           text        CHECK (note IS NULL OR length(note) <= 500),
    actor_id       uuid        NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX key_custody_events_key_idx ON key_custody_events (key_id, created_at);
CREATE TRIGGER key_custody_events_no_update BEFORE UPDATE OR DELETE ON key_custody_events FOR EACH ROW EXECUTE FUNCTION append_only_guard();

CREATE TABLE legal_holds (
    id           uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    account_id   uuid        NOT NULL REFERENCES domain_accounts(id),
    reason       text        NOT NULL CHECK (length(reason) BETWEEN 3 AND 500),
    placed_by    text        NOT NULL,
    active       boolean     NOT NULL DEFAULT true,
    created_at   timestamptz NOT NULL DEFAULT now(),
    released_at  timestamptz
);
CREATE INDEX legal_holds_account_idx ON legal_holds (account_id) WHERE active;

CREATE TABLE privacy_requests (
    id           uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    account_id   uuid        NOT NULL REFERENCES domain_accounts(id),
    kind         text        NOT NULL CHECK (kind IN ('ACCESS','EXPORT','RECTIFICATION','RESTRICTION','ERASURE')),
    details      text        CHECK (details IS NULL OR length(details) <= 2000),
    state        text        NOT NULL DEFAULT 'RECEIVED' CHECK (state IN ('RECEIVED','IN_REVIEW','FULFILLED','REJECTED','BLOCKED_LEGAL_HOLD','BLOCKED_OBLIGATIONS')),
    reason_code  text,
    due_at       timestamptz NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX privacy_requests_account_idx ON privacy_requests (account_id, created_at DESC);

CREATE TABLE account_closures (
    id            uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    account_id    uuid        NOT NULL REFERENCES domain_accounts(id),
    state         text        NOT NULL CHECK (state IN ('CLOSURE_PENDING','CLOSED','BLOCKED','CANCELLED')),
    blockers      jsonb       NOT NULL DEFAULT '[]'::jsonb,
    reason        text        CHECK (reason IS NULL OR length(reason) <= 500),
    requested_at  timestamptz NOT NULL DEFAULT now(),
    closed_at     timestamptz
);
CREATE UNIQUE INDEX account_closures_open_uniq ON account_closures (account_id) WHERE state IN ('CLOSURE_PENDING','BLOCKED');

CREATE TABLE account_preferences (
    account_id        uuid PRIMARY KEY REFERENCES domain_accounts(id),
    locale            text        NOT NULL DEFAULT 'en-NG' CHECK (locale ~ '^[a-z]{2}(-[A-Z]{2})?$'),
    timezone          text        NOT NULL DEFAULT 'Africa/Lagos' CHECK (length(timezone) BETWEEN 3 AND 64),
    channels          text[]      NOT NULL DEFAULT ARRAY['EMAIL','IN_APP'],
    quiet_hours       jsonb,
    accessibility     jsonb       NOT NULL DEFAULT '{}'::jsonb,
    version           bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    updated_at        timestamptz NOT NULL DEFAULT now()
);

-- Insurance incidents: references to the owner's policy and the insurer's
-- claim only; settlement comes from the insurer or source, never PM.
CREATE TABLE insurance_incidents (
    id               uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    mandate_source   text        NOT NULL CHECK (mandate_source IN ('OWNER','BUSINESS')),
    mandate_id       uuid        NOT NULL,
    property_id      uuid        NOT NULL,
    incident_type    text        NOT NULL CHECK (incident_type IN ('WATER_DAMAGE','FIRE','THEFT','STORM','ACCIDENTAL_DAMAGE','LIABILITY','OTHER')),
    occurred_at      timestamptz NOT NULL,
    description      text        NOT NULL CHECK (length(description) BETWEEN 3 AND 4000),
    policy_ref       text        CHECK (policy_ref IS NULL OR length(policy_ref) <= 120),
    claim_ref        text        CHECK (claim_ref IS NULL OR length(claim_ref) <= 120),
    evidence_media   uuid[]      NOT NULL DEFAULT '{}',
    state            text        NOT NULL DEFAULT 'REPORTED' CHECK (state IN ('REPORTED','EVIDENCE_SUBMITTED','CLAIM_LODGED_EXTERNALLY','CLOSED')),
    reported_by      uuid        NOT NULL REFERENCES domain_accounts(id),
    version          bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX insurance_incidents_mandate_idx ON insurance_incidents (mandate_source, mandate_id, created_at DESC);

-- +goose Down
DROP TABLE insurance_incidents;
DROP TABLE account_preferences;
DROP TABLE account_closures;
DROP TABLE privacy_requests;
DROP TABLE legal_holds;
DROP TRIGGER key_custody_events_no_update ON key_custody_events;
DROP TABLE key_custody_events;
DROP TABLE key_references;
DROP TRIGGER handover_events_no_update ON handover_events;
DROP TABLE handover_events;
