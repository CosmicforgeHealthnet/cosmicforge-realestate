-- +goose Up
-- Use the same durable retry and receipt queue as visits and recalls.
ALTER TABLE customer_provider_alerts
 DROP CONSTRAINT customer_provider_alerts_kind_check,
 DROP CONSTRAINT customer_provider_alerts_check1,
 ADD COLUMN claim_version bigint,
 ADD COLUMN claim_state text,
 ADD CONSTRAINT customer_alert_kind CHECK(kind IN ('ASSIGNED','REPLACED','RELEASED','DELAYED','CHECKED_IN','NO_SHOW','ACCESS_DENIED','SUBMITTED','DUE','MISSED','SUSPENDED','RECALLED','CLAIM')),
 ADD CONSTRAINT customer_alert_source CHECK(CASE WHEN kind='CLAIM' THEN
 event_type='artisan.claim.changed.v1' AND claim_version IS NOT NULL AND claim_version>0 AND claim_state IS NOT NULL
 AND booking_id IS NULL AND slot_id IS NULL
 ELSE claim_version IS NULL AND claim_state IS NULL AND
 CASE WHEN kind='RECALLED' THEN buyer_id IS NOT NULL AND slot_id IS NULL AND booking_id IS NULL
 ELSE (buyer_id IS NULL)=(booking_id IS NULL) AND (buyer_id IS NULL)=(slot_id IS NULL) END END);
-- +goose Down
ALTER TABLE customer_provider_alerts
 DROP CONSTRAINT customer_alert_kind,
 DROP CONSTRAINT customer_alert_source,
 DROP COLUMN claim_version,
 DROP COLUMN claim_state,
 ADD CONSTRAINT customer_provider_alerts_kind_check CHECK(kind IN ('ASSIGNED','REPLACED','RELEASED','DELAYED','CHECKED_IN','NO_SHOW','ACCESS_DENIED','SUBMITTED','DUE','MISSED','SUSPENDED','RECALLED')),
 ADD CONSTRAINT customer_provider_alerts_check1 CHECK(CASE WHEN kind='RECALLED' THEN buyer_id IS NOT NULL AND slot_id IS NULL AND booking_id IS NULL
 ELSE (buyer_id IS NULL)=(booking_id IS NULL) AND (buyer_id IS NULL)=(slot_id IS NULL) END);
