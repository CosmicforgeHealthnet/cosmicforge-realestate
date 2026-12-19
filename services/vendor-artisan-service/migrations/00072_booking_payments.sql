-- +goose Up
CREATE TABLE artisan_booking_payments (
 id uuid PRIMARY KEY,
 booking_id uuid NOT NULL REFERENCES artisan_service_bookings(id),
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 owner_id uuid NOT NULL REFERENCES domain_accounts(id),
 buyer_ref uuid NOT NULL,
 wallet_ref uuid NOT NULL,
 proof_ref uuid NOT NULL,
 version bigint NOT NULL CHECK(version>0),
 expires_at timestamptz NOT NULL,
 agreement_digest text NOT NULL CHECK(length(agreement_digest)=64),
 report_digest text NOT NULL CHECK(length(report_digest)=64),
 labour_minor bigint NOT NULL CHECK(labour_minor>0),
 materials_minor bigint NOT NULL CHECK(materials_minor>=0),
 callout_minor bigint NOT NULL CHECK(callout_minor>=0),
 terms_digest text CHECK(length(terms_digest)=64),
 amount_minor bigint CHECK(amount_minor>=labour_minor+materials_minor+callout_minor),
 intent_ref uuid UNIQUE,
 allocation_ref uuid UNIQUE,
 refunded_minor bigint NOT NULL DEFAULT 0 CHECK(refunded_minor>=0 AND refunded_minor<=amount_minor),
 state text NOT NULL DEFAULT 'READY' CHECK(state IN ('READY','PENDING','FUNDED','REVIEW','REFUNDED','FAILED','EXPIRED')),
 next_check timestamptz,
 attempts int NOT NULL DEFAULT 0,
 checked_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(),
 CHECK((state='READY' OR state='EXPIRED')=(terms_digest IS NULL)),
 CHECK((terms_digest IS NULL)=(amount_minor IS NULL)),
 CHECK(allocation_ref IS NULL OR intent_ref IS NOT NULL),
 CHECK(state<>'FUNDED' OR allocation_ref IS NOT NULL)
);
CREATE UNIQUE INDEX artisan_booking_paying ON artisan_booking_payments(booking_id) WHERE state NOT IN ('FAILED','EXPIRED');
CREATE INDEX artisan_booking_payment_due ON artisan_booking_payments(next_check) WHERE next_check IS NOT NULL;
-- Outstanding service payment attempts remain binding even after the
-- physical work has ended. Payment clears protected allocations separately.
ALTER VIEW provider_open_commitments RENAME TO provider_nonbooking_commitments;
CREATE VIEW provider_open_commitments AS
 SELECT * FROM provider_nonbooking_commitments
 UNION ALL SELECT workspace_id,'ARTISAN','JOB_PAYMENT',id FROM artisan_booking_payments
 WHERE state IN ('PENDING','REVIEW') OR state='READY' AND expires_at>now();
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM artisan_booking_payments) THEN RAISE EXCEPTION 'retain service payment records'; END IF;
END $$;
-- +goose StatementEnd
DROP VIEW provider_open_commitments;
ALTER VIEW provider_nonbooking_commitments RENAME TO provider_open_commitments;
DROP TABLE artisan_booking_payments;
