-- +goose Up
-- PM-10 trust (spec §14, S14-04/05): ratings only from verified source
-- relationships (one per relationship and rater, never self-review), Admin
-- moderation; complaints decided by Admin with an optional profile
-- restriction, one appeal by the manager. Decision history is append-only.

CREATE TABLE manager_ratings (
    id                 uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    mandate_source     text        NOT NULL CHECK (mandate_source IN ('OWNER','BUSINESS')),
    mandate_id         uuid        NOT NULL,
    manager_account_id uuid        NOT NULL REFERENCES domain_accounts(id),
    rater_party_id     uuid        NOT NULL,
    rater_actor_id     uuid        NOT NULL,
    score              smallint    NOT NULL CHECK (score BETWEEN 1 AND 5),
    comment            text        CHECK (comment IS NULL OR length(comment) <= 2000),
    state              text        NOT NULL DEFAULT 'PUBLISHED' CHECK (state IN ('PUBLISHED','HIDDEN')),
    hidden_reason      text,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    UNIQUE (mandate_source, mandate_id, rater_party_id),
    CHECK (rater_actor_id <> manager_account_id)
);
CREATE INDEX manager_ratings_manager_idx ON manager_ratings (manager_account_id, created_at DESC);

CREATE TABLE manager_complaints (
    id                   uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    mandate_source       text        NOT NULL CHECK (mandate_source IN ('OWNER','BUSINESS')),
    mandate_id           uuid        NOT NULL,
    manager_account_id   uuid        NOT NULL REFERENCES domain_accounts(id),
    complainant_party_id uuid        NOT NULL,
    category             text        NOT NULL CHECK (category IN ('SERVICE_QUALITY','CONDUCT','FINANCIAL','SAFETY','DATA_PRIVACY','OTHER')),
    description          text        NOT NULL CHECK (length(description) BETWEEN 10 AND 4000),
    state                text        NOT NULL DEFAULT 'OPEN' CHECK (state IN ('OPEN','UPHELD','DISMISSED','APPEALED','APPEAL_UPHELD','APPEAL_OVERTURNED')),
    restricted           boolean     NOT NULL DEFAULT false,
    version              bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX manager_complaints_manager_idx ON manager_complaints (manager_account_id, created_at DESC);
CREATE INDEX manager_complaints_state_idx ON manager_complaints (state, created_at);

CREATE TABLE complaint_history (
    id            uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    complaint_id  uuid        NOT NULL REFERENCES manager_complaints(id),
    from_state    text,
    to_state      text        NOT NULL,
    note          text        CHECK (note IS NULL OR length(note) <= 2000),
    actor         text        NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX complaint_history_idx ON complaint_history (complaint_id, created_at);
CREATE TRIGGER complaint_history_no_update BEFORE UPDATE OR DELETE ON complaint_history FOR EACH ROW EXECUTE FUNCTION append_only_guard();

-- +goose Down
DROP TRIGGER complaint_history_no_update ON complaint_history;
DROP TABLE complaint_history;
DROP TABLE manager_complaints;
DROP TABLE manager_ratings;
