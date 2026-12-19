-- +goose Up
CREATE TABLE provider_workspaces (
    id             uuid PRIMARY KEY,
    legal_type     text NOT NULL CHECK (legal_type IN ('INDIVIDUAL','BUSINESS')),
    created_by     uuid NOT NULL REFERENCES domain_accounts(id),
    created_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, created_by)
);

CREATE TABLE provider_workspace_memberships (
    workspace_id   uuid NOT NULL REFERENCES provider_workspaces(id),
    account_id     uuid NOT NULL REFERENCES domain_accounts(id),
    membership     text NOT NULL CHECK (membership = 'OWNER'),
    PRIMARY KEY (workspace_id, account_id),
    FOREIGN KEY (workspace_id, account_id) REFERENCES provider_workspaces(id, created_by)
);

CREATE TABLE provider_onboarding_flows (
    id             uuid PRIMARY KEY,
    workspace_id   uuid NOT NULL UNIQUE,
    account_id     uuid NOT NULL,
    state          text NOT NULL DEFAULT 'DRAFT' CHECK (state = 'DRAFT'),
    created_at     timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (workspace_id, account_id) REFERENCES provider_workspace_memberships(workspace_id, account_id)
);

CREATE INDEX provider_onboarding_by_account ON provider_onboarding_flows (account_id, created_at DESC, id DESC);

CREATE TABLE provider_role_applications (
    flow_id        uuid NOT NULL REFERENCES provider_onboarding_flows(id),
    role           text NOT NULL CHECK (role IN ('VENDOR','ARTISAN')),
    state          text NOT NULL DEFAULT 'DRAFT' CHECK (state = 'DRAFT'),
    PRIMARY KEY (flow_id, role)
);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM provider_onboarding_flows) THEN
        RAISE EXCEPTION 'provider onboarding is in use; roll back the binary with this schema retained';
    END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE provider_role_applications, provider_onboarding_flows, provider_workspace_memberships, provider_workspaces;
