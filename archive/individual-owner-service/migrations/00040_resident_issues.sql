-- +goose Up
ALTER TABLE maintenance_requests DROP CONSTRAINT maintenance_requests_reported_by_type_check,
 ADD CHECK(reported_by_type IN ('OWNER','MANAGER','TENANT','GUEST','SYSTEM'));

CREATE TABLE maintenance_resident_reports (
 request_id uuid PRIMARY KEY REFERENCES maintenance_requests(id),
 actor_ref uuid NOT NULL,
 issue_ref uuid NOT NULL,
 tenancy_id uuid REFERENCES tenancies(id),
 booking_id uuid REFERENCES shortlet_bookings(id),
 receipt_digest text NOT NULL CHECK(receipt_digest ~ '^[0-9a-f]{64}$'),
 CHECK(num_nonnulls(tenancy_id,booking_id)=1),
 UNIQUE(actor_ref,issue_ref)
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM maintenance_resident_reports) THEN RAISE EXCEPTION 'retain resident maintenance report origins'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE maintenance_resident_reports;
ALTER TABLE maintenance_requests DROP CONSTRAINT maintenance_requests_reported_by_type_check,
 ADD CHECK(reported_by_type IN ('OWNER','MANAGER','TENANT','SYSTEM'));
