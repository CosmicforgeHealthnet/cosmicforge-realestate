-- +goose Up
-- The additional term has its own buyer-approved quote. The original
-- deposit, checkout and evidence remain immutable in the parent history.
ALTER TABLE vendor_rentals
 ADD COLUMN continuation_of uuid REFERENCES vendor_rentals(id),
 ADD CONSTRAINT rental_continuation CHECK(
   continuation_of IS NULL OR
   (continuation_of<>id AND agreement->'terms'->>'continuation_of'=continuation_of::text
    AND (agreement->'terms'->>'deposit_minor')::bigint=0
    AND state IN ('QUOTED','HELD','PAYMENT_PENDING','CANCELLED','EXPIRED','CLOSED')));
CREATE INDEX vendor_rental_continuations ON vendor_rentals(continuation_of,state) WHERE continuation_of IS NOT NULL;
-- Equipment can return to the depot following a failed delivery before
-- customer possession. Avoid inventing a handover timestamp.
-- +goose StatementBegin
DO $$
DECLARE prior_name name;
BEGIN
 SELECT conname INTO STRICT prior_name FROM pg_constraint WHERE conrelid='vendor_rentals'::regclass
 AND contype='c' AND pg_get_constraintdef(oid) LIKE '%returned_at IS NULL%handed_at IS NOT NULL%';
 EXECUTE format('ALTER TABLE vendor_rentals DROP CONSTRAINT %I',prior_name);
END $$;
-- +goose StatementEnd
ALTER TABLE vendor_rentals ADD CONSTRAINT rental_return_custody
 CHECK(returned_at IS NULL OR handed_at IS NOT NULL OR agreement ? 'dispatched_at' AND NOT agreement ? 'received_at');
CREATE TABLE vendor_rental_remedies(
 id uuid PRIMARY KEY,
 rental_id uuid NOT NULL REFERENCES vendor_rentals(id),
 request jsonb NOT NULL,
 inspection jsonb NOT NULL,
 admin_case uuid UNIQUE,
 state text NOT NULL DEFAULT 'QUEUED' CHECK(state IN ('QUEUED','IN_REVIEW','APPROVED','DECLINED')),
 created_at timestamptz NOT NULL DEFAULT now(),
 next_attempt timestamptz DEFAULT now(),
 CHECK((state='QUEUED')=(admin_case IS NULL)),
 CHECK((state IN ('QUEUED','IN_REVIEW'))=(next_attempt IS NOT NULL))
);
CREATE UNIQUE INDEX vendor_active_rental_remedy ON vendor_rental_remedies(rental_id) WHERE state<>'DECLINED';
CREATE INDEX vendor_pending_rental_remedy ON vendor_rental_remedies(next_attempt) WHERE next_attempt IS NOT NULL;
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_rentals WHERE continuation_of IS NOT NULL OR agreement ? 'dispatched_at') OR EXISTS(SELECT FROM vendor_rental_remedies) THEN
  RAISE EXCEPTION 'retain paid term extensions, deliveries and rental remedies';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE vendor_rental_remedies;
ALTER TABLE vendor_rentals DROP CONSTRAINT rental_return_custody, ADD CHECK(returned_at IS NULL OR handed_at IS NOT NULL), DROP COLUMN continuation_of;
