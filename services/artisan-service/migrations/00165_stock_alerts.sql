-- +goose Up
-- These are recommendations only. A source must still be current when
-- the vendor opens the alert or starts a separately approved RFQ.
CREATE TABLE vendor_stock_alerts(
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 rule_id uuid REFERENCES vendor_replenishment_rules(id),
 lot_id uuid REFERENCES vendor_stock_lots(id),
 source_version bigint NOT NULL CHECK(source_version>0),
 opened_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 cleared_at timestamptz,
 CHECK(num_nonnulls(rule_id,lot_id)=1)
);
CREATE UNIQUE INDEX vendor_open_reorder ON vendor_stock_alerts(rule_id) WHERE cleared_at IS NULL;
CREATE UNIQUE INDEX vendor_open_expiry ON vendor_stock_alerts(lot_id) WHERE cleared_at IS NULL;
CREATE INDEX vendor_alert_workspace ON vendor_stock_alerts(workspace_id,id DESC);
CREATE INDEX vendor_lots_for_expiry ON vendor_stock_lots(expires_at,id)
 WHERE expires_at IS NOT NULL AND owner_ref='VENDOR' AND on_hand>0;
CREATE VIEW vendor_stock_alert_sources AS
 SELECT l.workspace_id,l.warehouse_id,l.sku_id,l.unit,'EXPIRED'::text kind,l.id source_id,l.version,
 l.on_hand quantity,l.expires_at
 FROM vendor_stock_lots l
 WHERE l.expires_at<=now() AND l.owner_ref='VENDOR' AND l.on_hand>0
 UNION ALL
 SELECT r.workspace_id,r.warehouse_id,r.sku_id,r.unit,'REORDER',r.id,r.version,r.target-stock.available,NULL
 FROM vendor_replenishment_rules r
 JOIN vendor_warehouses w ON w.id=r.warehouse_id AND w.closed_at IS NULL
 JOIN vendor_product_skus k ON k.workspace_id=r.workspace_id AND k.variant_id=r.sku_id
 JOIN vendor_products p ON p.id=k.product_id AND p.state<>'ARCHIVED' AND p.recall_state=''
 JOIN vendor_product_versions v ON v.product_id=p.id AND v.version=p.version
 CROSS JOIN LATERAL (
 SELECT coalesce(sum(l.on_hand-h.held),0) available FROM vendor_stock_lots l
 CROSS JOIN LATERAL (SELECT coalesce(sum(qty),0) held FROM vendor_stock_reservations
 WHERE lot_id=l.id AND state='HELD' AND expires_at>now()) h
 WHERE l.warehouse_id=r.warehouse_id AND l.sku_id=r.sku_id AND l.unit=r.unit AND l.owner_ref='VENDOR'
 AND (l.expires_at IS NULL OR l.expires_at>now())) stock
 WHERE r.target>0 AND stock.available<=r.threshold AND v.payload->'attributes'->>'unit_of_sale'=r.unit
 AND v.payload->'variants' @> jsonb_build_array(jsonb_build_object('id',r.sku_id));
-- +goose Down
DROP VIEW vendor_stock_alert_sources;
DROP INDEX vendor_lots_for_expiry;
DROP TABLE vendor_stock_alerts;
