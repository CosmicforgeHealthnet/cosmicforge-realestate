-- +goose Up
-- Changes are appended under a warehouse row lock. Retiring a rule returns
-- the warehouse to mandatory owner approval, never automatic adjustment.
CREATE TABLE provider_stock_approval_rules (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 warehouse_id uuid NOT NULL,
 version bigint NOT NULL CHECK (version>0),
 membership_id uuid REFERENCES provider_staff(id),
 membership_version bigint CHECK (membership_version>0),
 owner_id uuid NOT NULL REFERENCES domain_accounts(id),
 reason text NOT NULL CHECK (length(reason) BETWEEN 3 AND 500),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 FOREIGN KEY(workspace_id,warehouse_id) REFERENCES vendor_warehouses(workspace_id,id),
 UNIQUE(warehouse_id,version),
 CHECK ((membership_id IS NULL)=(membership_version IS NULL))
);
CREATE INDEX stock_rules_by_workspace ON provider_stock_approval_rules(workspace_id,warehouse_id,version DESC);
CREATE INDEX stock_rules_by_member ON provider_stock_approval_rules(membership_id);
CREATE TABLE provider_stock_counterchecks (
 count_id uuid NOT NULL REFERENCES vendor_stock_counts(id),
 rule_id uuid NOT NULL REFERENCES provider_stock_approval_rules(id),
 checked_by uuid NOT NULL REFERENCES domain_accounts(id),
 reason text NOT NULL CHECK (length(reason) BETWEEN 3 AND 500),
 checked_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(count_id,rule_id)
);
CREATE INDEX stock_checks_by_rule ON provider_stock_counterchecks(rule_id);
CREATE TRIGGER fixed_stock_check BEFORE UPDATE OR DELETE ON provider_stock_counterchecks
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TRIGGER fixed_stock_rule BEFORE UPDATE OR DELETE ON provider_stock_approval_rules
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_stock_approval_rules) THEN RAISE EXCEPTION 'retain warehouse approval history'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE provider_stock_counterchecks,provider_stock_approval_rules;
