-- +goose Up
CREATE TABLE vendor_product_imports (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 created_by uuid NOT NULL,
 payload jsonb NOT NULL CHECK(jsonb_typeof(payload)='array'),
 issues jsonb NOT NULL CHECK(jsonb_typeof(issues)='array'),
 product_ids uuid[],
 created_at timestamptz NOT NULL DEFAULT now(),
 expires_at timestamptz NOT NULL DEFAULT now()+interval '1 hour',
 committed_at timestamptz,
 FOREIGN KEY(workspace_id,created_by) REFERENCES provider_workspace_memberships(workspace_id,account_id),
 CHECK((product_ids IS NULL)=(committed_at IS NULL))
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT 1 FROM vendor_product_imports WHERE committed_at IS NOT NULL) THEN
  RAISE EXCEPTION 'committed imports exist; preserve history';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_product_imports;
