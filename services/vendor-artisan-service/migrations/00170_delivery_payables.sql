-- +goose Up
ALTER TABLE provider_commercial_invoices DROP CONSTRAINT provider_commercial_invoices_source_check,
 ADD CHECK(source IN ('GOODS','MANUFACTURING','RENTAL','POS','SUPPLY','PURCHASE','SERVICE','CREW','DELIVERY'));
-- +goose StatementBegin
DO $$
BEGIN
 EXECUTE 'CREATE VIEW provider_before_delivery_sources AS ' || pg_get_viewdef('provider_commercial_sources'::regclass);
END $$;
-- +goose StatementEnd
CREATE OR REPLACE VIEW provider_commercial_sources AS
 SELECT * FROM provider_before_delivery_sources
 UNION ALL
 SELECT 'DELIVERY',j.id,o.workspace_id,'VENDOR','PAYABLE',w.warehouse_id,j.state,
 h.state='ACCEPTED' AND h.inspected_at IS NOT NULL AND j.state='DELIVERED' AND j.proof_ref IS NOT NULL AND j.job_ref IS NOT NULL AND j.quote_ref IS NOT NULL AND j.remote_version>0 AND j.fee_minor>0,
 jsonb_build_array(jsonb_build_object('order_id',o.id,'shipment_id',h.id,'mode',d.mode,'fee_payer','VENDOR',
 'quantity',j.terms->'quantity','unit',j.terms->'unit','delivery_minor',j.fee_minor,'delivered_at',j.updated_at)),
 j.fee_minor,NULL,0,0,NULL,0,0,0,0,NULL
 FROM vendor_transport_jobs j JOIN vendor_delivery_requests d ON d.shipment_id=j.shipment_id AND d.mode='KARRYAM'
 JOIN vendor_shipments h ON h.id=j.shipment_id JOIN vendor_seller_orders o ON o.id=h.order_id
 JOIN vendor_pickup_windows w ON w.id=h.window_id
 WHERE j.terms->>'mode'=d.mode AND j.terms->>'order_id'=o.id::text AND j.terms->>'warehouse_id'=w.warehouse_id::text
 AND coalesce(d.appointment->>'fee_payer','VENDOR')='VENDOR';
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_commercial_invoices WHERE source='DELIVERY') THEN RAISE EXCEPTION 'retain carrier obligations'; END IF;
 EXECUTE 'CREATE OR REPLACE VIEW provider_commercial_sources AS ' || pg_get_viewdef('provider_before_delivery_sources'::regclass);
END $$;
-- +goose StatementEnd
DROP VIEW provider_before_delivery_sources;
ALTER TABLE provider_commercial_invoices DROP CONSTRAINT provider_commercial_invoices_source_check,
 ADD CHECK(source IN ('GOODS','MANUFACTURING','RENTAL','POS','SUPPLY','PURCHASE','SERVICE','CREW'));
