-- +goose Up
CREATE TABLE provider_workspace_selections (
    account_id    uuid PRIMARY KEY,
    workspace_id  uuid NOT NULL,
    selected_at   timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (workspace_id, account_id) REFERENCES provider_workspace_memberships(workspace_id, account_id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE provider_workspace_selections;
