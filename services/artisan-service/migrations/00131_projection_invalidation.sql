-- +goose Up
-- Do not take a projection lock in a business transaction. Keep a distinct
-- marker per outbox event so a concurrent commit cannot be lost while the
-- worker is rebuilding the previous snapshot.
CREATE TABLE provider_metric_invalidations (
 event_id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX provider_metric_invalidations_workspace ON provider_metric_invalidations(workspace_id);
CREATE INDEX provider_metric_invalidations_age ON provider_metric_invalidations(created_at);

-- +goose StatementBegin
CREATE FUNCTION queue_metric_refresh() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE ws uuid;
BEGIN
 CASE NEW.event_type
 WHEN 'artisan.seller_order.updated.v1' THEN
   SELECT workspace_id INTO ws FROM vendor_seller_orders WHERE id=NEW.aggregate_id;
 WHEN 'artisan.shipment.changed.v1' THEN
   SELECT o.workspace_id INTO ws FROM vendor_shipments s JOIN vendor_seller_orders o ON o.id=s.order_id WHERE s.id=NEW.aggregate_id;
 WHEN 'artisan.return.changed.v1' THEN
   SELECT o.workspace_id INTO ws FROM vendor_returns r JOIN vendor_order_lines l ON l.id=r.line_id JOIN vendor_seller_orders o ON o.id=l.order_id WHERE r.id=NEW.aggregate_id;
 WHEN 'artisan.job_request.changed.v1' THEN
   SELECT s.workspace_id INTO ws FROM artisan_job_requests j JOIN artisan_services s ON s.id=j.service_id WHERE j.id=NEW.aggregate_id;
 WHEN 'artisan.booking.changed.v1','artisan.visit.changed.v1','artisan.component.changed.v1','artisan.crew.changed.v1' THEN
   SELECT s.workspace_id INTO ws FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_services s ON s.id=t.service_id WHERE b.id=NEW.aggregate_id;
 WHEN 'artisan.invoice.issued.v1','artisan.obligation.changed.v1' THEN
   SELECT workspace_id INTO ws FROM provider_commercial_invoices WHERE id=NEW.aggregate_id;
 WHEN 'artisan.pos.receipt_changed.v1' THEN
   SELECT w.workspace_id INTO ws FROM vendor_pos_receipts r JOIN vendor_pos_registers p ON p.id=r.register_id JOIN vendor_warehouses w ON w.id=p.warehouse_id WHERE r.id=NEW.aggregate_id;
 WHEN 'artisan.custom_order.changed.v1','artisan.production.completed.v1','artisan.production.started.v1','artisan.quality.rejected.v1' THEN
   SELECT workspace_id INTO ws FROM vendor_custom_orders WHERE id=NEW.aggregate_id;
 WHEN 'artisan.rental.state_changed.v1' THEN
   SELECT e.workspace_id INTO ws FROM vendor_rentals r JOIN vendor_equipment e ON e.id=r.equipment_id WHERE r.id=NEW.aggregate_id;
 ELSE RETURN NEW;
 END CASE;
 INSERT INTO provider_metric_invalidations(event_id,workspace_id)
 SELECT NEW.event_id,workspace_id FROM provider_metric_projections WHERE workspace_id=ws AND requested_at>now()-interval '24 hours'
 ON CONFLICT(event_id) DO NOTHING;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER provider_metric_notice AFTER INSERT ON outbox_events FOR EACH ROW
 WHEN (NEW.producer='artisan-service') EXECUTE FUNCTION queue_metric_refresh();

-- +goose Down
DROP TRIGGER provider_metric_notice ON outbox_events;
DROP FUNCTION queue_metric_refresh();
DROP TABLE provider_metric_invalidations;
