-- +goose Up
-- The upstream event only nominates an immutable source record. No
-- destination, customer id or message text comes from the broker.
CREATE TABLE customer_recall_sources(
 event_id uuid PRIMARY KEY,
 recall_id uuid NOT NULL,
 product_id uuid NOT NULL,
 product_version bigint NOT NULL CHECK(product_version>0),
 verified_at timestamptz,
 next_attempt timestamptz DEFAULT now(),
 expires_at timestamptz NOT NULL
);
CREATE INDEX customer_recall_retry ON customer_recall_sources(next_attempt) WHERE next_attempt IS NOT NULL;
CREATE TABLE customer_provider_alerts (
 recall_event_id uuid REFERENCES customer_recall_sources(event_id),
 event_id uuid PRIMARY KEY,
 resource_id uuid NOT NULL,
 event_type text NOT NULL,
 kind text NOT NULL CHECK(kind IN ('ASSIGNED','REPLACED','RELEASED','DELAYED','CHECKED_IN','NO_SHOW','ACCESS_DENIED','SUBMITTED','DUE','MISSED','SUSPENDED','RECALLED')),
 buyer_id uuid REFERENCES domain_accounts(id),
 booking_id uuid,
 slot_id uuid,
 created_at timestamptz NOT NULL DEFAULT now(),
 expires_at timestamptz NOT NULL,
 next_attempt timestamptz DEFAULT now(),
 attempts integer NOT NULL DEFAULT 0,
 polls integer NOT NULL DEFAULT 0,
 state text NOT NULL DEFAULT 'PENDING' CHECK(state IN ('PENDING','ACCEPTED','INACTIVE','EXHAUSTED','EXPIRED','SENT','PARTIAL','FAILED_FINAL','SUPPRESSED','UNKNOWN')),
 notification_id uuid UNIQUE,
 CHECK((kind='RECALLED')=(recall_event_id IS NOT NULL)),
 CHECK(CASE WHEN kind='RECALLED' THEN buyer_id IS NOT NULL AND slot_id IS NULL AND booking_id IS NULL
 ELSE (buyer_id IS NULL)=(booking_id IS NULL) AND (buyer_id IS NULL)=(slot_id IS NULL) END),
 CHECK(notification_id IS NULL OR buyer_id IS NOT NULL),
 CHECK((state IN ('PENDING','ACCEPTED'))=(next_attempt IS NOT NULL))
);
CREATE INDEX customer_appointment_retry ON customer_provider_alerts(next_attempt,event_id) WHERE next_attempt IS NOT NULL;
CREATE INDEX customer_appointment_history ON customer_provider_alerts(buyer_id,event_id DESC) WHERE buyer_id IS NOT NULL;
CREATE UNIQUE INDEX customer_appointment_occurrence ON customer_provider_alerts(booking_id,slot_id,kind) WHERE kind IN ('DUE','MISSED','SUSPENDED');
CREATE UNIQUE INDEX customer_recall_once ON customer_provider_alerts(resource_id,buyer_id) WHERE kind='RECALLED';
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM customer_provider_alerts) THEN
  RAISE EXCEPTION 'retain appointment notification decisions';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE customer_provider_alerts,customer_recall_sources;
