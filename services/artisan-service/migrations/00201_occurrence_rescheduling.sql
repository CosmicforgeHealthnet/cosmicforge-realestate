-- +goose Up
-- Recovery work survives early termination. A future appointment moved
-- by agreement remains subject to ordinary pause and termination rules.
ALTER TABLE artisan_return_visits ADD COLUMN reschedule boolean NOT NULL DEFAULT false;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_return_visits WHERE reschedule) THEN
  RAISE EXCEPTION 'retain occurrence rescheduling history';
 END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE artisan_return_visits DROP COLUMN reschedule;
