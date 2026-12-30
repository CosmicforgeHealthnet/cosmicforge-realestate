-- The one registry of Ownesto IDs and of voluntary links between the accounts
-- of the five applications. It never decides who a person is: identity cases
-- stay in verification_cases, accounts and sessions in their own services.
-- A contact point is kept only as a keyed digest.

-- +goose Up
-- +goose StatementBegin
CREATE TABLE ownesto_accounts (
    ref_id        uuid PRIMARY KEY,
    product       text        NOT NULL CHECK (product IN ('marketplace','property-operations','property-manager','professional-services','artisan')),
    subject_id    uuid        NOT NULL,
    ownesto_id    text        NOT NULL UNIQUE CHECK (ownesto_id ~ '^[A-HJ-NP-Z2-9]{10}$' AND ownesto_id ~ '[A-Z]' AND ownesto_id ~ '[2-9]'),
    state         text        NOT NULL CHECK (state IN ('ACTIVE','SUSPENDED','RETIRED')),
    masked_name   text        NOT NULL DEFAULT '' CHECK (char_length(masked_name) <= 80),
    name_digests  text[]      NOT NULL DEFAULT '{}',
    email_digest  text,
    phone_digest  text,
    -- Where the identity case of this account is kept, when another service
    -- identity holds it (Property Operations keeps people under its Owner part).
    identity_domain  text   NOT NULL,
    identity_subject uuid   NOT NULL,
    revision      bigint      NOT NULL CHECK (revision > 0),
    created_at    timestamptz NOT NULL,
    updated_at    timestamptz NOT NULL,
    retired_at    timestamptz,
    CONSTRAINT ownesto_accounts_subject UNIQUE (product, subject_id),
    CONSTRAINT ownesto_accounts_retired CHECK ((state = 'RETIRED') = (retired_at IS NOT NULL)),
    -- A tombstone keeps the identifier and nothing about the person.
    CONSTRAINT ownesto_accounts_tombstone CHECK (state <> 'RETIRED' OR (masked_name = '' AND name_digests = '{}' AND email_digest IS NULL AND phone_digest IS NULL))
);
CREATE INDEX ownesto_accounts_email ON ownesto_accounts (product, email_digest) WHERE email_digest IS NOT NULL;
CREATE INDEX ownesto_accounts_phone ON ownesto_accounts (product, phone_digest) WHERE phone_digest IS NOT NULL;

-- An identifier is permanent: it never moves to another account and is never
-- given out again.
CREATE FUNCTION ownesto_accounts_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'an Ownesto ID is retired, never deleted';
    END IF;
    IF (NEW.ref_id, NEW.product, NEW.subject_id, NEW.ownesto_id, NEW.created_at)
        IS DISTINCT FROM (OLD.ref_id, OLD.product, OLD.subject_id, OLD.ownesto_id, OLD.created_at) THEN
        RAISE EXCEPTION 'an Ownesto ID and its account are permanent';
    END IF;
    IF OLD.state = 'RETIRED' THEN
        RAISE EXCEPTION 'a retired Ownesto ID does not change';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER ownesto_accounts_guard BEFORE UPDATE OR DELETE ON ownesto_accounts
    FOR EACH ROW EXECUTE FUNCTION ownesto_accounts_guard();

-- target_ref is null when nothing matched. The requester sees the same record
-- either way, and it runs out at the same time.
CREATE TABLE ownesto_link_requests (
    id               uuid PRIMARY KEY,
    pair_key         text        NOT NULL,
    initiator_ref    uuid        NOT NULL REFERENCES ownesto_accounts (ref_id),
    target_ref       uuid        REFERENCES ownesto_accounts (ref_id),
    target_product   text        NOT NULL,
    lookup_kind      text        NOT NULL CHECK (lookup_kind IN ('OWNESTO_ID','EMAIL','PHONE')),
    lookup_digest    text        NOT NULL,
    purpose          text        NOT NULL CHECK (char_length(purpose) BETWEEN 3 AND 200),
    scopes           text[]      NOT NULL CHECK (cardinality(scopes) BETWEEN 1 AND 10),
    consent_hash     text        NOT NULL,
    state            text        NOT NULL CHECK (state IN ('PENDING','APPROVED','REJECTED','CANCELLED','EXPIRED','REVIEW')),
    reason           text        CHECK (reason ~ '^[A-Z][A-Z0-9_]{1,63}$'),
    initiator_proof  text        NOT NULL UNIQUE,
    target_proof     text        UNIQUE,
    version          integer     NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at       timestamptz NOT NULL,
    updated_at       timestamptz NOT NULL,
    expires_at       timestamptz NOT NULL,
    decided_at       timestamptz,
    CONSTRAINT ownesto_link_requests_two CHECK (initiator_ref IS DISTINCT FROM target_ref),
    CONSTRAINT ownesto_link_requests_decided CHECK ((state = 'PENDING') = (decided_at IS NULL)),
    CONSTRAINT ownesto_link_requests_approved CHECK (state <> 'APPROVED' OR (target_ref IS NOT NULL AND target_proof IS NOT NULL))
);
CREATE UNIQUE INDEX ownesto_link_requests_pending ON ownesto_link_requests (pair_key) WHERE state = 'PENDING';
CREATE INDEX ownesto_link_requests_out ON ownesto_link_requests (initiator_ref, created_at DESC);
CREATE INDEX ownesto_link_requests_in ON ownesto_link_requests (target_ref, created_at DESC) WHERE target_ref IS NOT NULL;
CREATE INDEX ownesto_link_requests_lookup ON ownesto_link_requests (lookup_digest, created_at DESC);
CREATE INDEX ownesto_link_requests_expiry ON ownesto_link_requests (expires_at) WHERE state = 'PENDING';

CREATE TABLE ownesto_links (
    id               uuid PRIMARY KEY,
    pair_key         text        NOT NULL,
    request_id       uuid        NOT NULL UNIQUE REFERENCES ownesto_link_requests (id),
    a_ref            uuid        NOT NULL REFERENCES ownesto_accounts (ref_id),
    b_ref            uuid        NOT NULL REFERENCES ownesto_accounts (ref_id),
    scopes           text[]      NOT NULL,
    state            text        NOT NULL CHECK (state IN ('ACTIVE','SUSPENDED','REVOKED')),
    -- Sharing waits for a review when the verified names do not agree. The link
    -- itself then opens nothing.
    sharing          text        NOT NULL CHECK (sharing IN ('OPEN','HELD')),
    -- Why it is suspended: ACCOUNT ends by itself, REPORT needs a decision.
    suspended_for    text        CHECK (suspended_for IN ('ACCOUNT','REPORT')),
    reported_by_ref  uuid        REFERENCES ownesto_accounts (ref_id),
    cleared_at       timestamptz,
    reason           text        CHECK (reason ~ '^[A-Z][A-Z0-9_]{1,63}$'),
    version          integer     NOT NULL DEFAULT 1 CHECK (version > 0),
    approved_at      timestamptz NOT NULL,
    updated_at       timestamptz NOT NULL,
    revoked_at       timestamptz,
    CONSTRAINT ownesto_links_order CHECK (a_ref < b_ref),
    CONSTRAINT ownesto_links_suspended CHECK ((state = 'SUSPENDED') = (suspended_for IS NOT NULL)),
    CONSTRAINT ownesto_links_revoked CHECK ((state = 'REVOKED') = (revoked_at IS NOT NULL))
);
CREATE UNIQUE INDEX ownesto_links_live ON ownesto_links (a_ref, b_ref) WHERE state <> 'REVOKED';
CREATE INDEX ownesto_links_a ON ownesto_links (a_ref, approved_at DESC);
CREATE INDEX ownesto_links_b ON ownesto_links (b_ref, approved_at DESC);

CREATE TABLE ownesto_link_blocks (
    blocker_ref uuid        NOT NULL REFERENCES ownesto_accounts (ref_id),
    blocked_ref uuid        NOT NULL REFERENCES ownesto_accounts (ref_id),
    created_at  timestamptz NOT NULL,
    PRIMARY KEY (blocker_ref, blocked_ref)
);

-- Consent history. a_ref and b_ref say who may read the entry.
CREATE TABLE ownesto_link_events (
    id           uuid PRIMARY KEY,
    request_id   uuid        NOT NULL REFERENCES ownesto_link_requests (id),
    link_id      uuid        REFERENCES ownesto_links (id),
    action       text        NOT NULL CHECK (action IN ('REQUESTED','APPROVED','REJECTED','CANCELLED','EXPIRED','REPORTED','SUSPENDED','RESTORED','REVOKED','SHARING_HELD','SHARING_OPENED','REVIEWED')),
    actor_ref    uuid        REFERENCES ownesto_accounts (ref_id),
    staff_id     uuid,
    reason       text,
    scopes       text[]      NOT NULL,
    consent_hash text        NOT NULL,
    occurred_at  timestamptz NOT NULL
);
CREATE INDEX ownesto_link_events_request ON ownesto_link_events (request_id, id);
CREATE INDEX ownesto_link_events_link ON ownesto_link_events (link_id, id) WHERE link_id IS NOT NULL;
CREATE FUNCTION ownesto_link_events_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'consent history is append-only';
END
$$;
CREATE TRIGGER ownesto_link_events_guard BEFORE UPDATE OR DELETE ON ownesto_link_events
    FOR EACH ROW EXECUTE FUNCTION ownesto_link_events_guard();

-- One message for each event, recipient and channel. The recipient's own
-- service sends it: only that service knows the address.
CREATE TABLE ownesto_link_alerts (
    id              uuid PRIMARY KEY,
    event_id        uuid        NOT NULL REFERENCES ownesto_link_events (id),
    recipient_ref   uuid        NOT NULL REFERENCES ownesto_accounts (ref_id),
    other_ref       uuid        NOT NULL REFERENCES ownesto_accounts (ref_id),
    channel         text        NOT NULL CHECK (channel IN ('IN_APP','EMAIL','SMS')),
    state           text        NOT NULL CHECK (state IN ('QUEUED','SENT','DELIVERED','FAILED','UNAVAILABLE')),
    reason          text        CHECK (reason ~ '^[A-Z][A-Z0-9_]{1,63}$'),
    notification_id uuid,
    attempts        integer     NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at timestamptz,
    created_at      timestamptz NOT NULL,
    updated_at      timestamptz NOT NULL,
    CONSTRAINT ownesto_link_alerts_once UNIQUE (event_id, recipient_ref, channel)
);
CREATE INDEX ownesto_link_alerts_due ON ownesto_link_alerts (next_attempt_at) WHERE next_attempt_at IS NOT NULL;
CREATE INDEX ownesto_link_alerts_inbox ON ownesto_link_alerts (recipient_ref, id DESC) WHERE channel = 'IN_APP';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT FROM ownesto_accounts) THEN
        RAISE EXCEPTION 'issued Ownesto IDs and consent records are permanent; retain the additive schema';
    END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE ownesto_link_alerts, ownesto_link_events, ownesto_link_blocks, ownesto_links, ownesto_link_requests, ownesto_accounts;
DROP FUNCTION ownesto_accounts_guard, ownesto_link_events_guard;
