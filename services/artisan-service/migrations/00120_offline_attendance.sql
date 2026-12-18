-- +goose Up
-- Existing arrival reports remain immutable. Without a recorded assignment
-- context an old report cannot establish that the current crew was present.
ALTER TABLE artisan_arrival_reports
 ADD COLUMN report_id uuid UNIQUE,
 ADD COLUMN assignment_id uuid REFERENCES artisan_crew_assignments(id);
CREATE TABLE artisan_arrival_decisions (
 report_id uuid PRIMARY KEY REFERENCES artisan_arrival_reports(report_id),
 status text NOT NULL CHECK(status IN ('MATCHED','DISMISSED')),
 decided_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TRIGGER artisan_arrival_decision_fixed BEFORE UPDATE OR DELETE ON artisan_arrival_decisions
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
ALTER TABLE artisan_field_records
 DROP CONSTRAINT artisan_field_records_kind_check,
 DROP CONSTRAINT artisan_field_records_status_check,
 ADD COLUMN decided_at timestamptz,
 ADD CONSTRAINT artisan_field_records_kind_check CHECK(kind IN ('PROGRESS','TIME','CHECKLIST','EVIDENCE','CHECK_IN','CHECK_OUT')),
 ADD CONSTRAINT artisan_field_records_status_check CHECK(
   (kind IN ('CHECK_IN','CHECK_OUT') AND status IN ('PENDING','CONFLICT','MATCHED','DISMISSED')
    AND (decided_at IS NOT NULL)=(status IN ('MATCHED','DISMISSED')) AND detail=kind)
   OR (kind NOT IN ('CHECK_IN','CHECK_OUT') AND status IN ('RECORDED','CONFLICT','ACKNOWLEDGED','DISMISSED'))
 );
CREATE UNIQUE INDEX artisan_field_attendance ON artisan_field_records(grant_id,kind)
 WHERE kind IN ('CHECK_IN','CHECK_OUT') AND status IN ('PENDING','MATCHED');
CREATE INDEX artisan_attendance_pending ON artisan_field_records(grant_id) WHERE status='PENDING';
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_arrival_reports WHERE report_id IS NOT NULL)
 OR EXISTS(SELECT FROM artisan_field_records WHERE kind IN ('CHECK_IN','CHECK_OUT'))
 THEN RAISE EXCEPTION 'retain recorded attendance and independent confirmation'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE artisan_arrival_decisions;
DROP INDEX artisan_attendance_pending,artisan_field_attendance;
ALTER TABLE artisan_arrival_reports DROP COLUMN assignment_id,DROP COLUMN report_id;
ALTER TABLE artisan_field_records
 DROP CONSTRAINT artisan_field_records_kind_check,
 DROP CONSTRAINT artisan_field_records_status_check,
 DROP COLUMN decided_at,
 ADD CONSTRAINT artisan_field_records_kind_check CHECK(kind IN ('PROGRESS','TIME','CHECKLIST','EVIDENCE')),
 ADD CONSTRAINT artisan_field_records_status_check CHECK(status IN ('RECORDED','CONFLICT','ACKNOWLEDGED','DISMISSED'));
