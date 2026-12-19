-- +goose Up
-- The alert refers to an actual slot. The crew grant is checked again
-- before the notification worker can disclose the neutral template.
ALTER TABLE provider_activity_notices
 ADD COLUMN occurrence_booking uuid,
 ADD COLUMN occurrence_slot uuid,
 ADD COLUMN occurrence_kind text,
 ADD COLUMN crew_assignment_id uuid REFERENCES artisan_crew_assignments(id),
 ADD CONSTRAINT notice_occurrence_fk FOREIGN KEY(occurrence_booking,occurrence_slot,occurrence_kind)
 REFERENCES artisan_occurrence_alerts(booking_id,slot_id,kind) MATCH FULL,
 ADD CONSTRAINT notice_crew_context CHECK(
 (crew_assignment_id IS NULL OR occurrence_booking IS NOT NULL) AND
 (occurrence_booking IS NULL OR (template_key='artisan.provider_recurring' AND category='ACTIVITY' AND workspace_id IS NOT NULL))
 );
CREATE UNIQUE INDEX recurring_owner_notices ON provider_activity_notices(occurrence_booking,occurrence_slot,occurrence_kind)
 WHERE occurrence_booking IS NOT NULL AND crew_assignment_id IS NULL;
CREATE INDEX recurring_staff_notices ON provider_activity_notices(crew_assignment_id)
 WHERE crew_assignment_id IS NOT NULL;
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_activity_notices WHERE occurrence_booking IS NOT NULL) THEN
  RAISE EXCEPTION 'retain occurrence recipient evidence';
 END IF;
END $$;
-- +goose StatementEnd
DROP INDEX recurring_staff_notices,recurring_owner_notices;
ALTER TABLE provider_activity_notices DROP CONSTRAINT notice_crew_context,DROP CONSTRAINT notice_occurrence_fk,
 DROP COLUMN crew_assignment_id,DROP COLUMN occurrence_kind,DROP COLUMN occurrence_slot,DROP COLUMN occurrence_booking;
