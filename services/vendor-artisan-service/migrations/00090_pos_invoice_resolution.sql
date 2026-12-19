-- +goose Up
-- Returned receipts stay ineligible for new documents. An existing issued
-- invoice closes only once the credit matches the actual full adjustment.
CREATE OR REPLACE VIEW provider_invoice_balances AS
SELECT i.*,s.source_state,s.payment_ref,s.fee_minor,s.verified_minor,s.cash_minor,s.refunded_minor,s.inventory_cost_minor,
 c.credit_minor,c.tax_credit_minor,x.expenses_minor,
 greatest(0,i.amount_minor-c.credit_minor-s.verified_minor-s.cash_minor+greatest(0,s.refunded_minor-i.deposit_minor)) AS outstanding_minor,
 (s.source IS NULL OR NOT s.eligible AND NOT (
    i.issued_at IS NOT NULL AND i.source='POS' AND s.source_state IN ('VOID','RETURN')
    AND c.credit_minor=i.amount_minor AND c.tax_credit_minor=coalesce(i.tax_minor,0)
    AND s.refunded_minor=i.amount_minor AND s.verified_minor+s.cash_minor=i.amount_minor
    AND (s.payment_ref IS NULL AND s.cash_minor=i.amount_minor OR EXISTS(
      SELECT FROM vendor_pos_charges charge WHERE charge.id=i.source_id AND charge.id=s.payment_ref
      AND charge.state='REFUNDED' AND charge.review_outcome='APPROVED'
    ))
 ) OR s.amount_minor IS DISTINCT FROM i.amount_minor OR i.lines IS DISTINCT FROM s.lines
 OR s.verified_minor+s.cash_minor-s.refunded_minor>i.amount_minor-c.credit_minor OR s.refunded_minor>c.credit_minor+i.deposit_minor) AS exception
FROM provider_commercial_invoices i LEFT JOIN provider_commercial_sources s ON s.source=i.source AND s.source_id=i.source_id AND s.workspace_id=i.workspace_id
CROSS JOIN LATERAL(SELECT coalesce(sum(amount_minor),0)::bigint credit_minor,coalesce(sum(tax_minor),0)::bigint tax_credit_minor FROM provider_credit_notes n WHERE n.invoice_id=i.id)c
CROSS JOIN LATERAL(SELECT coalesce(sum(amount_minor),0)::bigint expenses_minor FROM provider_expenses e WHERE e.invoice_id=i.id)x;

-- +goose Down
CREATE OR REPLACE VIEW provider_invoice_balances AS
SELECT i.*,s.source_state,s.payment_ref,s.fee_minor,s.verified_minor,s.cash_minor,s.refunded_minor,s.inventory_cost_minor,
 c.credit_minor,c.tax_credit_minor,x.expenses_minor,
 greatest(0,i.amount_minor-c.credit_minor-s.verified_minor-s.cash_minor+greatest(0,s.refunded_minor-i.deposit_minor)) AS outstanding_minor,
 (s.source IS NULL OR NOT s.eligible OR s.amount_minor IS DISTINCT FROM i.amount_minor OR i.lines IS DISTINCT FROM s.lines
 OR s.verified_minor+s.cash_minor-s.refunded_minor>i.amount_minor-c.credit_minor OR s.refunded_minor>c.credit_minor+i.deposit_minor) AS exception
FROM provider_commercial_invoices i LEFT JOIN provider_commercial_sources s ON s.source=i.source AND s.source_id=i.source_id AND s.workspace_id=i.workspace_id
CROSS JOIN LATERAL(SELECT coalesce(sum(amount_minor),0)::bigint credit_minor,coalesce(sum(tax_minor),0)::bigint tax_credit_minor FROM provider_credit_notes n WHERE n.invoice_id=i.id)c
CROSS JOIN LATERAL(SELECT coalesce(sum(amount_minor),0)::bigint expenses_minor FROM provider_expenses e WHERE e.invoice_id=i.id)x;
