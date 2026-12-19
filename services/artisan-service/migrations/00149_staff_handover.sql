-- +goose Up
-- Opaque key tags identify the asset, never a physical code or secret.
CREATE TABLE provider_staff_custody (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 warehouse_id uuid NOT NULL,
 member_id uuid NOT NULL,
 asset_kind text NOT NULL CHECK(asset_kind IN ('WAREHOUSE_KEY','STOCK_LOT')),
 asset_id uuid NOT NULL,
 issued_by uuid NOT NULL REFERENCES domain_accounts(id),
 issued_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 received_at timestamptz,
 recovered_at timestamptz,
 recovered_by uuid REFERENCES domain_accounts(id),
 recovery_reason text,
 FOREIGN KEY(workspace_id,warehouse_id) REFERENCES vendor_warehouses(workspace_id,id),
 FOREIGN KEY(workspace_id,member_id) REFERENCES provider_staff(workspace_id,id),
 CHECK(received_at IS NULL OR received_at>=issued_at),
 CHECK((recovered_at IS NULL AND recovered_by IS NULL AND recovery_reason IS NULL) OR
       (recovered_at IS NOT NULL AND recovered_at>=coalesce(received_at,issued_at) AND recovered_by IS NOT NULL AND recovery_reason IS NOT NULL AND length(recovery_reason) BETWEEN 3 AND 500))
);
CREATE UNIQUE INDEX one_staff_custodian ON provider_staff_custody(workspace_id,asset_kind,asset_id) WHERE recovered_at IS NULL;
CREATE INDEX staff_custody_scope ON provider_staff_custody(member_id,id DESC);
CREATE INDEX staff_custody_warehouse ON provider_staff_custody(warehouse_id) WHERE recovered_at IS NULL;
CREATE TABLE provider_staff_exit_cases (
 member_id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 membership_version bigint NOT NULL CHECK(membership_version>0),
 opened_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 affected_bookings uuid[] NOT NULL,
 released_shifts uuid[] NOT NULL,
 closed_at timestamptz,
 closed_by uuid REFERENCES domain_accounts(id),
 resolution text,
 FOREIGN KEY(workspace_id,member_id) REFERENCES provider_staff(workspace_id,id),
 CHECK((closed_at IS NULL AND closed_by IS NULL AND resolution IS NULL) OR
       (closed_at IS NOT NULL AND closed_at>=opened_at AND closed_by IS NOT NULL AND resolution IS NOT NULL AND length(resolution) BETWEEN 3 AND 500))
);
CREATE INDEX staff_exit_queue ON provider_staff_exit_cases(workspace_id,member_id DESC) WHERE closed_at IS NULL;
-- +goose StatementBegin
CREATE FUNCTION open_staff_exit() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE shifts uuid[];
BEGIN
 WITH released AS (UPDATE artisan_worker_shifts s SET withdrawn_at=clock_timestamp()
 FROM artisan_worker_checks k WHERE s.qualification_id=k.id AND k.membership_id=NEW.id
 AND s.withdrawn_at IS NULL AND s.ends_at>clock_timestamp() RETURNING s.id)
 SELECT coalesce(array_agg(id ORDER BY id),'{}') INTO shifts FROM released;
 INSERT INTO provider_staff_exit_cases(member_id,workspace_id,membership_version,released_shifts,affected_bookings)
 SELECT NEW.id,NEW.workspace_id,NEW.version,shifts,ARRAY(
 SELECT DISTINCT b.id FROM artisan_service_bookings b JOIN artisan_crew_assignments ca ON ca.booking_id=b.id AND ca.slot_id=b.slot_id
 JOIN artisan_worker_shifts sh ON sh.id=ca.shift_id JOIN artisan_worker_checks k ON k.id=sh.qualification_id
 WHERE k.membership_id=NEW.id AND ca.released_at IS NULL AND b.state='CONFIRMED' AND b.visit_state<>'COMPLETED' ORDER BY b.id);
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER provider_departure_case AFTER UPDATE OF state ON provider_staff
 FOR EACH ROW WHEN(OLD.state='ACTIVE' AND NEW.state<>'ACTIVE') EXECUTE FUNCTION open_staff_exit();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_staff_exit_cases) OR EXISTS(SELECT FROM provider_staff_custody) THEN RAISE EXCEPTION 'retain custody and departure records'; END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER provider_departure_case ON provider_staff;
DROP FUNCTION open_staff_exit();
DROP TABLE provider_staff_exit_cases,provider_staff_custody;
