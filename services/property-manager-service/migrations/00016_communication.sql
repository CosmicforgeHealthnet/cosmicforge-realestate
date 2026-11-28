-- +goose Up
-- PM-12 communication contexts (spec §16, S16-01): CF Meet conversation
-- references bound to a mandate, with explicit participant grants. PM never
-- stores message content. Until CF Meet is activated a context stays
-- PENDING_EXTERNAL and no join link is issued (fail closed); participant
-- grants end with the mandate.

CREATE TABLE communication_contexts (
    id              uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    mandate_source  text        NOT NULL CHECK (mandate_source IN ('OWNER','BUSINESS')),
    mandate_id      uuid        NOT NULL,
    property_id     uuid        NOT NULL,
    purpose         text        NOT NULL CHECK (purpose IN ('GENERAL','MAINTENANCE','VIEWING','TENANCY','INSPECTION','INCIDENT','HANDOVER','BOOKING')),
    subject_ref     text        CHECK (subject_ref IS NULL OR length(subject_ref) <= 128),
    title           text        NOT NULL CHECK (length(title) BETWEEN 3 AND 200),
    external_ref    text        CHECK (external_ref IS NULL OR length(external_ref) <= 128),
    state           text        NOT NULL DEFAULT 'PENDING_EXTERNAL' CHECK (state IN ('PENDING_EXTERNAL','ACTIVE','CLOSED')),
    created_by      uuid        NOT NULL REFERENCES domain_accounts(id),
    version         bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    closed_at       timestamptz
);
CREATE INDEX communication_contexts_mandate_idx ON communication_contexts (mandate_source, mandate_id, created_at DESC);

CREATE TABLE context_participants (
    id                  uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    context_id          uuid        NOT NULL REFERENCES communication_contexts(id),
    participant_domain  text        NOT NULL CHECK (participant_domain IN ('individual-owner','property-manager','marketplace','artisan','professional-services','business-operations')),
    participant_ref     uuid        NOT NULL,
    role                text        NOT NULL CHECK (role IN ('OWNER','MANAGER','STAFF','TENANT','GUEST','PROVIDER','PROFESSIONAL','ORGANISATION')),
    granted_by          uuid        NOT NULL,
    granted_at          timestamptz NOT NULL DEFAULT now(),
    revoked_at          timestamptz,
    revoked_reason      text        CHECK (revoked_reason IS NULL OR length(revoked_reason) <= 200)
);
CREATE UNIQUE INDEX context_participants_active_uniq ON context_participants (context_id, participant_domain, participant_ref) WHERE revoked_at IS NULL;

-- +goose Down
DROP TABLE context_participants;
DROP TABLE communication_contexts;
