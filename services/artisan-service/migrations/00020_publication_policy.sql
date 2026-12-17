-- +goose Up
CREATE TABLE provider_publication_policies (
    id uuid PRIMARY KEY,
    type_id uuid NOT NULL,
    schema_version integer NOT NULL,
    revision bigint NOT NULL CHECK (revision>0),
    effective_at timestamptz NOT NULL,
    policy jsonb NOT NULL,
    digest text NOT NULL CHECK (length(digest)=64),
    maker_id uuid NOT NULL,
    checker_id uuid NOT NULL CHECK (checker_id<>maker_id),
    recorded_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(type_id,revision),
    FOREIGN KEY(type_id,schema_version) REFERENCES provider_taxonomy_schema_drafts(node_id,version)
);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM provider_publication_policies) THEN
        RAISE EXCEPTION 'publication policy history exists; retain the additive schema';
    END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE provider_publication_policies;
