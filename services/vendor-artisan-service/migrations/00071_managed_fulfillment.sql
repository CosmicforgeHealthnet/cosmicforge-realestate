-- +goose Up
ALTER TABLE managed_supply_requests ADD COLUMN organisation_id uuid,
 ADD COLUMN direct_order boolean NOT NULL DEFAULT false,
 DROP CONSTRAINT managed_supply_requests_state_check,
 ADD CHECK(state IN ('RESERVED','REQUESTED','CANCELLED','RETURN_REQUESTED','DISPATCHED','ACCEPTED','DISPUTED'));
CREATE TABLE managed_supply_deliveries (
 id uuid PRIMARY KEY,
 request_id uuid NOT NULL REFERENCES managed_supply_requests(id),
 seller_id uuid NOT NULL REFERENCES domain_accounts(id),
 version bigint NOT NULL CHECK(version>1),
 qty numeric NOT NULL CHECK(qty>0),
 reference text NOT NULL CHECK(length(reference) BETWEEN 4 AND 80),
 digest text UNIQUE NOT NULL CHECK(length(digest)=64),
 dispatched_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 decision text CHECK(decision IN ('ACCEPT','DISPUTE')),
 decision_id uuid UNIQUE,
 reason text,
 decided_at timestamptz,
 CHECK((decision_id IS NULL)=(decision IS NULL) AND (decided_at IS NULL)=(decision IS NULL)),
 UNIQUE(request_id,version)
);
CREATE UNIQUE INDEX one_pending_delivery ON managed_supply_deliveries(request_id) WHERE decision IS NULL;
ALTER TABLE vendor_stock_movements DROP CONSTRAINT movement_authority,DROP CONSTRAINT movement_shipment,
 ADD COLUMN delivery_id uuid UNIQUE REFERENCES managed_supply_deliveries(id),
 ADD CONSTRAINT movement_shipment CHECK(num_nonnulls(shipment_id,delivery_id)=CASE WHEN action='HANDOVER' THEN 1 ELSE 0 END),
 ADD CONSTRAINT movement_authority CHECK (
   (commerce_hold IS NULL AND (action='EXPIRE')=(actor_id IS NULL) AND (action='HANDOVER')=(delivery_id IS NOT NULL))
   OR (commerce_hold IS NOT NULL AND action IN ('HOLD','RELEASE','EXPIRE','HANDOVER') AND actor_id IS NULL AND delivery_id IS NULL)
 );
-- Non-Marketplace requests use per-order opaque buyer refs. They must not
-- authorize a Marketplace conversation, including after a booking is issued.
ALTER VIEW provider_communication_resources RENAME TO provider_communication_base;
CREATE VIEW provider_communication_resources AS SELECT b.* FROM provider_communication_base b
 WHERE b.buyer_domain<>'marketplace' OR NOT EXISTS(SELECT FROM managed_supply_requests s WHERE s.id=b.buyer_ref);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM managed_supply_deliveries) OR EXISTS(SELECT FROM managed_supply_requests WHERE direct_order OR organisation_id IS NOT NULL) THEN
  RAISE EXCEPTION 'retain source obligations and delivery evidence';
 END IF;
END
$$;
-- +goose StatementEnd
DROP VIEW provider_communication_resources;
ALTER VIEW provider_communication_base RENAME TO provider_communication_resources;
ALTER TABLE vendor_stock_movements DROP CONSTRAINT movement_authority,DROP CONSTRAINT movement_shipment,DROP COLUMN delivery_id,
 ADD CONSTRAINT movement_shipment CHECK((shipment_id IS NOT NULL)=(action='HANDOVER')),
 ADD CONSTRAINT movement_authority CHECK (
   (commerce_hold IS NULL AND (action='EXPIRE')=(actor_id IS NULL) AND action<>'HANDOVER')
   OR (commerce_hold IS NOT NULL AND action IN ('HOLD','RELEASE','EXPIRE','HANDOVER') AND actor_id IS NULL)
 );
DROP TABLE managed_supply_deliveries;
ALTER TABLE managed_supply_requests DROP COLUMN organisation_id,DROP COLUMN direct_order,DROP CONSTRAINT managed_supply_requests_state_check,
 ADD CHECK(state IN ('RESERVED','REQUESTED','CANCELLED','RETURN_REQUESTED'));
