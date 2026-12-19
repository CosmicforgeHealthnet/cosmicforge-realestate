-- +goose Up
-- Anchor the public safety notification after the ordinary outbox purge.
-- Never create a synthetic event for legacy rows with no surviving receipt.
ALTER TABLE vendor_recall_cases ADD COLUMN decision_event uuid UNIQUE,
 ADD CONSTRAINT recall_event_state CHECK(decision_event IS NULL OR state='RECALLED');
UPDATE vendor_recall_cases c SET decision_event=(
 SELECT ev.event_id FROM outbox_events ev
 WHERE ev.aggregate_id=c.id AND ev.aggregate_type='product_recall' AND ev.producer='artisan-service'
 AND ev.event_type='artisan.product_recall.changed.v1' AND ev.payload->>'state'='RECALLED'
 AND ev.payload->>'product_id'=c.product_id::text AND ev.payload->>'product_version'=c.product_version::text
 ORDER BY ev.occurred_at DESC,ev.event_id LIMIT 1
) WHERE c.state='RECALLED';
-- +goose Down
ALTER TABLE vendor_recall_cases DROP COLUMN decision_event;
