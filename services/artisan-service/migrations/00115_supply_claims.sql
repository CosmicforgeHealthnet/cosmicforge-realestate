-- +goose Up
ALTER TABLE managed_supply_requests DROP CONSTRAINT managed_supply_requests_state_check,
 ADD CHECK(state IN ('RESERVED','REQUESTED','CANCELLED','RETURN_REQUESTED','DISPATCHED','ACCEPTED','DISPUTED',
 'CLAIM_OPEN','CLAIM_AUTHORIZED','CLAIM_DECLINED','CLAIM_OFFERED','CLAIM_CLOSED','CLAIM_DISPUTED'));
CREATE TABLE managed_supply_claim_events (
 request_id uuid NOT NULL REFERENCES managed_supply_requests(id),
 version bigint NOT NULL CHECK(version BETWEEN 1 AND 4),
 delivery_id uuid NOT NULL REFERENCES managed_supply_deliveries(id),
 seller_actor uuid REFERENCES domain_accounts(id),
 source_action_id uuid UNIQUE,
 event jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(request_id,version),
 CHECK(num_nonnulls(seller_actor,source_action_id)=1),
 CHECK((event->>'version')::bigint=version AND (event->>'request_id')::uuid=request_id AND length(event->>'digest')=64)
);
CREATE TRIGGER fixed_supply_claim_events BEFORE UPDATE OR DELETE ON managed_supply_claim_events
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM managed_supply_claim_events) THEN RAISE EXCEPTION 'retain supplier remedy history'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE managed_supply_claim_events;
ALTER TABLE managed_supply_requests DROP CONSTRAINT managed_supply_requests_state_check,
 ADD CHECK(state IN ('RESERVED','REQUESTED','CANCELLED','RETURN_REQUESTED','DISPATCHED','ACCEPTED','DISPUTED'));
