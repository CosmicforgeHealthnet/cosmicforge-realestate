-- +goose Up
CREATE TABLE provider_policy_drafts (
    id uuid PRIMARY KEY,
    type_id uuid NOT NULL CHECK (substring(type_id::text,15,1)='5'),
    revision bigint NOT NULL CHECK(revision>0),
    policy jsonb NOT NULL,
    digest text NOT NULL CHECK(length(digest)=64),
    maker_id uuid NOT NULL REFERENCES domain_accounts(id),
    checker_id uuid REFERENCES domain_accounts(id),
    rationale text,
    state text NOT NULL CHECK(state IN ('DRAFT','SUBMITTED','APPROVED','REJECTED','PUBLISHED')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (checker_id IS NULL OR maker_id<>checker_id),
    CHECK ((state IN ('APPROVED','REJECTED','PUBLISHED'))=(checker_id IS NOT NULL))
);
CREATE UNIQUE INDEX provider_policy_revision ON provider_policy_drafts(type_id,revision) WHERE state<>'REJECTED';

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM provider_policy_drafts) THEN
        RAISE EXCEPTION 'policy history exists; retain the additive schema';
    END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE provider_policy_drafts;
