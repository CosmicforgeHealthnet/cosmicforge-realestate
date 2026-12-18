-- +goose Up
-- Named bundles are immutable. Retiring a bundle prevents new acceptance
-- without changing the historical permissions of active memberships.
CREATE TABLE provider_staff_templates (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 label text NOT NULL CHECK (char_length(label) BETWEEN 2 AND 80),
 permissions text[] NOT NULL CHECK(cardinality(permissions) BETWEEN 1 AND 6
  AND permissions <@ ARRAY['VENDOR_CASHIER','VENDOR_WAREHOUSE','VENDOR_REPORTS','ARTISAN_FIELD','ARTISAN_REPORTS','COMBINED_REPORTS']::text[]),
 warehouse_id uuid,
 created_by uuid NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 retired_at timestamptz,
 UNIQUE(workspace_id,id),
 FOREIGN KEY(workspace_id,created_by) REFERENCES provider_workspace_memberships(workspace_id,account_id),
 FOREIGN KEY(workspace_id,warehouse_id) REFERENCES vendor_warehouses(workspace_id,id),
 CHECK((warehouse_id IS NOT NULL)=('VENDOR_WAREHOUSE'=ANY(permissions) OR 'VENDOR_CASHIER'=ANY(permissions))),
 CHECK(NOT 'COMBINED_REPORTS'=ANY(permissions) OR permissions @> ARRAY['VENDOR_REPORTS','ARTISAN_REPORTS']::text[])
);
CREATE UNIQUE INDEX provider_staff_templates_labels ON provider_staff_templates(workspace_id,lower(label)) WHERE retired_at IS NULL;
ALTER TABLE provider_staff ADD COLUMN template_id uuid,
 ADD FOREIGN KEY (workspace_id,template_id) REFERENCES provider_staff_templates(workspace_id,id);
CREATE INDEX provider_staff_template_use ON provider_staff(template_id) WHERE template_id IS NOT NULL;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_staff_templates) THEN RAISE EXCEPTION 'retain membership provenance'; END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE provider_staff DROP COLUMN template_id;
DROP TABLE provider_staff_templates;
