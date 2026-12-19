-- +goose Up
-- Both pointers reference immutable, order-scoped proposals. The original
-- design and quote still govern dimensions, materials and Payment.
ALTER TABLE vendor_production_orders
 ADD COLUMN pending_variation bigint,
 ADD COLUMN variation_until timestamptz,
 ADD COLUMN approved_variation bigint,
 ADD CONSTRAINT factory_variation_deadline CHECK ((pending_variation IS NULL) = (variation_until IS NULL)),
 ADD CONSTRAINT factory_variation_newer CHECK (pending_variation > approved_variation),
 ADD FOREIGN KEY (order_id,pending_variation) REFERENCES vendor_manufacturing_history(order_id,version) DEFERRABLE INITIALLY DEFERRED,
 ADD FOREIGN KEY (order_id,approved_variation) REFERENCES vendor_manufacturing_history(order_id,version);
CREATE INDEX factory_variation_due ON vendor_production_orders(variation_until) WHERE pending_variation IS NOT NULL;

-- A delivered custom item remains an obligation through both advertised
-- windows. Earlier states and open remedy cases are already covered.
ALTER VIEW provider_open_commitments RENAME TO provider_before_factory_window_commitments;
CREATE VIEW provider_open_commitments AS
 SELECT * FROM provider_before_factory_window_commitments
 UNION ALL SELECT o.workspace_id,'VENDOR','MANUFACTURING',o.id
 FROM vendor_custom_orders o JOIN vendor_factory_deliveries d ON d.order_id=o.id
 WHERE o.state='DELIVERED' AND (d.warranty_until>now() OR d.return_until>now());

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_production_orders WHERE pending_variation IS NOT NULL OR approved_variation IS NOT NULL)
 OR EXISTS(SELECT FROM vendor_factory_deliveries WHERE warranty_until>now() OR return_until>now())
 THEN RAISE EXCEPTION 'retain manufacturing variations and aftercare commitments'; END IF;
END $$;
-- +goose StatementEnd
DROP VIEW provider_open_commitments;
ALTER VIEW provider_before_factory_window_commitments RENAME TO provider_open_commitments;
ALTER TABLE vendor_production_orders DROP COLUMN pending_variation, DROP COLUMN variation_until, DROP COLUMN approved_variation;
