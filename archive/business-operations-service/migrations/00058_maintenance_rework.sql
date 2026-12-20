-- +goose Up
-- A correction is performed against the original price. Only a source-
-- checked creation can add this immutable link to a completed assignment.
CREATE TABLE business_maintenance_rework (
 assignment_id uuid PRIMARY KEY,
 organisation_id uuid NOT NULL,
 work_order_id uuid NOT NULL,
 original_id uuid NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK(assignment_id<>original_id),
 FOREIGN KEY(organisation_id,work_order_id) REFERENCES work_orders(organisation_id,id),
 FOREIGN KEY(organisation_id,assignment_id) REFERENCES provider_assignment_refs(organisation_id,id),
 FOREIGN KEY(organisation_id,original_id) REFERENCES provider_assignment_refs(organisation_id,id)
);
CREATE INDEX business_maintenance_rework_source ON business_maintenance_rework(organisation_id,work_order_id,original_id);
CREATE TRIGGER maintenance_rework_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON business_maintenance_rework
 FOR EACH STATEMENT EXECUTE FUNCTION business_immutable_history();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM business_maintenance_rework) THEN RAISE EXCEPTION 'retain maintenance rework links'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE business_maintenance_rework;
