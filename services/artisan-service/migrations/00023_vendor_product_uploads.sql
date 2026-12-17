-- +goose Up
CREATE TABLE vendor_product_uploads (
 media_id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 created_by uuid NOT NULL,
 purpose text NOT NULL CHECK(purpose IN ('IMAGE','CERTIFICATION','SAFETY')),
 created_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(workspace_id,created_by) REFERENCES provider_workspace_memberships(workspace_id,account_id)
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT 1 FROM vendor_product_uploads) THEN
  RAISE EXCEPTION 'retain product upload ownership records';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_product_uploads;
