-- +goose Up
-- Education state has no effect on account, mandate or verification state.
CREATE TABLE manager_guide_progress (
    account_id uuid NOT NULL REFERENCES domain_accounts(id) ON DELETE CASCADE,
    workspace text NOT NULL,
    role_key text NOT NULL,
    tutorial_version integer NOT NULL CHECK (tutorial_version BETWEEN 1 AND 10000),
    revision bigint NOT NULL CHECK (revision > 0),
    progress jsonb NOT NULL CHECK (jsonb_typeof(progress) = 'object'),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id,workspace,role_key,tutorial_version)
);

-- +goose Down
DROP TABLE manager_guide_progress;
