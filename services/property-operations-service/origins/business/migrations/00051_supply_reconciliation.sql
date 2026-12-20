-- +goose Up
ALTER TABLE property_supply_history ALTER COLUMN actor_id DROP NOT NULL,
 ADD COLUMN actor_service text,
 ADD CONSTRAINT property_supply_actor CHECK (num_nonnulls(actor_id,actor_service)=1 AND (actor_service IS NULL OR actor_service='business-operations-service'));
ALTER TABLE property_supply_orders
 ADD COLUMN sync_after timestamptz NOT NULL DEFAULT (clock_timestamp()+interval '2 minutes'),
 ADD COLUMN sync_failures bigint NOT NULL DEFAULT 0 CHECK(sync_failures>=0),
 ADD COLUMN last_checked_at timestamptz;
CREATE INDEX property_supply_due ON property_supply_orders(sync_after,id)
 WHERE state NOT IN ('PENDING','CANCELLED','DECLINED','WITHDRAWN','EXPIRED');
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM property_supply_history WHERE actor_service IS NOT NULL) THEN
 RAISE EXCEPTION 'retain service-attributed supply history';
 END IF;
END
$$;
-- +goose StatementEnd
DROP INDEX property_supply_due;
ALTER TABLE property_supply_orders DROP COLUMN sync_after,DROP COLUMN sync_failures,DROP COLUMN last_checked_at;
ALTER TABLE property_supply_history DROP CONSTRAINT property_supply_actor,DROP COLUMN actor_service,ALTER COLUMN actor_id SET NOT NULL;
