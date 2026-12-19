-- +goose Up
-- The invoice was issued for a property command, while the registered
-- earnings authority is the seller's managed request. These are distinct IDs.
CREATE VIEW managed_earning_sources AS
 SELECT i.request_id authority_id,s.workspace_id,i.wallet_ref,s.command_id quote_ref,
 (i.invoice->>'amount_minor')::bigint-(i.invoice->>'tax_minor')::bigint-(i.invoice->>'fee_minor')::bigint net_minor,
 (r.request->>'allocation_id')::uuid protected_allocation,r.state return_state,r.refunded_minor,
 (i.invoice->>'expires_at')::timestamptz expires_at
 FROM managed_supply_invoices i JOIN managed_supply_requests s ON s.id=i.request_id
 JOIN managed_supply_deliveries d ON d.id=i.delivery_id AND d.request_id=s.id AND d.decision='ACCEPT'
 LEFT JOIN managed_supply_returns r ON r.original_id=i.request_id
 WHERE s.action='SUPPLY_PURCHASE' AND s.state='ACCEPTED'
 AND i.invoice->>'currency'='NGN' AND i.invoice->>'order_id'=s.id::text
 AND i.invoice->>'command_id'=s.command_id::text AND i.invoice->>'source_digest'=s.digest
 AND i.invoice->>'delivery_digest'=d.digest AND (r.return_id IS NULL OR
 (r.request->>'order_id'=i.request_id::text AND r.request->>'quote_id'=s.command_id::text AND r.request->>'amount_minor'=i.invoice->>'amount_minor'));
ALTER VIEW provider_earning_references RENAME TO provider_nonmanaged_references;
CREATE VIEW provider_earning_references AS
 SELECT * FROM provider_nonmanaged_references
 UNION ALL
 SELECT m.authority_id,m.workspace_id,'VENDOR',m.wallet_ref,m.quote_ref,
 (p.snapshot->>'intent_id')::uuid,(p.snapshot->>'allocation_id')::uuid
 FROM managed_earning_sources m LEFT JOIN provider_earning_outcomes p USING(authority_id)
 WHERE m.net_minor>0;
-- +goose Down
DROP VIEW provider_earning_references;
ALTER VIEW provider_nonmanaged_references RENAME TO provider_earning_references;
DROP VIEW managed_earning_sources;
