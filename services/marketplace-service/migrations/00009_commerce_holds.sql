-- +goose Up
ALTER TABLE commerce_checkouts DROP CONSTRAINT commerce_checkouts_state_check,
 ADD COLUMN hold_ref uuid UNIQUE,
 ADD CONSTRAINT commerce_checkouts_state_check CHECK(state IN ('DRAFT','QUOTED','HELD','CANCELLED')),
 ADD CHECK(state<>'HELD' OR hold_ref IS NOT NULL);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT 1 FROM commerce_checkouts WHERE hold_ref IS NOT NULL) THEN
  RAISE EXCEPTION 'retain checkout hold references';
 END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE commerce_checkouts DROP CONSTRAINT commerce_checkouts_state_check,DROP COLUMN hold_ref,
 ADD CONSTRAINT commerce_checkouts_state_check CHECK(state IN ('DRAFT','QUOTED','CANCELLED'));
