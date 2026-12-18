-- +goose Up
-- Pending requests do not shorten custody. Only acceptance moves ends_at.
ALTER TABLE vendor_rentals
 ADD COLUMN pending_return_at timestamptz,
 ADD CONSTRAINT rental_pending_return_consistent CHECK (
  (pending_return_at IS NOT NULL) = COALESCE(agreement->'early_return'->>'accepted'='false',false)
  AND (pending_return_at IS NULL OR
      (state='OUT' AND continuation_of IS NULL AND pending_return_at>starts_at
       AND pending_return_at<ends_at AND
       pending_return_at IS NOT DISTINCT FROM (agreement->'early_return'->>'return_by')::timestamptz))
  AND (COALESCE(agreement->'early_return'->>'accepted','false')<>'true'
       OR (continuation_of IS NULL AND ends_at IS NOT DISTINCT FROM (agreement->'early_return'->>'return_by')::timestamptz))
 );
CREATE INDEX rental_early_return_due ON vendor_rentals(pending_return_at) WHERE pending_return_at IS NOT NULL;

-- Keep one minimal immutable status for each completed physical return.
-- The history foreign key references the exact accepted version.
CREATE TABLE vendor_rental_closure_receipts(
 request_id uuid NOT NULL REFERENCES provider_privacy_requests(id),
 rental_id uuid NOT NULL,
 version bigint NOT NULL,
 equipment_state text NOT NULL,
 due_at timestamptz NOT NULL,
 returned_at timestamptz NOT NULL,
 PRIMARY KEY(request_id,rental_id),
 FOREIGN KEY(rental_id,version) REFERENCES vendor_rental_history(rental_id,version)
);
CREATE TRIGGER rental_closure_immutable BEFORE UPDATE OR DELETE ON vendor_rental_closure_receipts
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_rental_closure_receipts) OR EXISTS(SELECT FROM vendor_rental_history WHERE agreement ? 'early_return') THEN
  RAISE EXCEPTION 'retain rental return requests and decisions';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE vendor_rental_closure_receipts;
DROP INDEX rental_early_return_due;
ALTER TABLE vendor_rentals DROP CONSTRAINT rental_pending_return_consistent, DROP COLUMN pending_return_at;
