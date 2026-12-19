-- +goose Up
ALTER TABLE vendor_refund_requests ADD COLUMN inspection jsonb CHECK(jsonb_typeof(inspection)='object');
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_refund_requests WHERE inspection IS NOT NULL) THEN
  RAISE EXCEPTION 'retain reviewed return evidence';
 END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE vendor_refund_requests DROP COLUMN inspection;
