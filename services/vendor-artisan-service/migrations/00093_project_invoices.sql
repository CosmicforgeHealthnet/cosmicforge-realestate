-- +goose Up
-- Signed BOQs can opt into invoice matching. Keep issuance and the
-- principal's decision as two immutable records with no payment side effects.
CREATE TABLE project_supplier_invoices (
 id uuid PRIMARY KEY,
 order_id uuid NOT NULL UNIQUE REFERENCES project_supply_orders(id),
 seller uuid NOT NULL REFERENCES domain_accounts(id),
 reference uuid NOT NULL,
 amount bigint NOT NULL CHECK(amount>0),
 quantity numeric(30,6) NOT NULL CHECK(quantity>0),
 digest text NOT NULL CHECK(digest ~ '^[0-9a-f]{64}$'),
 issued_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(seller,reference)
);
CREATE TABLE project_invoice_matches (
 invoice_id uuid PRIMARY KEY REFERENCES project_supplier_invoices(id),
 principal uuid NOT NULL,
 receipt_digest text NOT NULL CHECK(receipt_digest ~ '^[0-9a-f]{64}$'),
 matched_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TRIGGER project_invoice_fixed BEFORE UPDATE OR DELETE ON project_supplier_invoices FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TRIGGER project_match_fixed BEFORE UPDATE OR DELETE ON project_invoice_matches FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE VIEW project_invoice_readback AS
SELECT i.order_id, b.request_id,
 jsonb_build_object('invoice_id',i.id,'order_id',i.order_id,'amount_minor',i.amount,'quantity',trim_scale(i.quantity)::text,
 'digest',i.digest,'receipt_digest',m.receipt_digest) payload
FROM project_supplier_invoices i
JOIN project_supply_orders o ON o.id=i.order_id AND o.dispatched_at IS NOT NULL
JOIN project_supply_offers b ON b.id=o.offer_id AND b.seller=i.seller AND b.amount=i.amount AND b.qty=i.quantity
JOIN project_supply_requests p ON p.id=b.request_id
LEFT JOIN project_invoice_matches m ON m.invoice_id=i.id AND m.principal=p.contractor AND o.received=i.quantity;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM project_supplier_invoices) THEN RAISE EXCEPTION 'retain supplier invoices and receipt matches'; END IF;
END
$$;
-- +goose StatementEnd
DROP VIEW project_invoice_readback;
DROP TABLE project_invoice_matches, project_supplier_invoices;
