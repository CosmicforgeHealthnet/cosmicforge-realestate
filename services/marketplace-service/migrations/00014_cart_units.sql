-- +goose Up
ALTER TABLE commerce_selections
 ADD COLUMN requested_unit text NOT NULL DEFAULT '',
 ADD COLUMN requested_quantity text NOT NULL DEFAULT '',
 ADD CONSTRAINT selection_units CHECK((requested_unit='')=(requested_quantity='') AND (kind='CART' OR requested_unit=''));
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM commerce_selections WHERE requested_unit<>'') THEN RAISE EXCEPTION 'retain buyer quantity inputs'; END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE commerce_selections DROP COLUMN requested_unit,DROP COLUMN requested_quantity;
