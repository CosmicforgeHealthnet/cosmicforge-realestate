-- +goose Up
-- Rental deposits belong to the payer. The hire authority can receive
-- only the separately quoted rental earnings.
CREATE TABLE vendor_hire_wallets(
 rental_id uuid PRIMARY KEY REFERENCES vendor_rentals,
 wallet_ref uuid NOT NULL,
 approved_by uuid NOT NULL REFERENCES domain_accounts
);
CREATE TABLE vendor_hire_collections(
 rental_id uuid PRIMARY KEY REFERENCES vendor_hire_wallets,
 intent_ref uuid NOT NULL UNIQUE,
 allocation_ref uuid NOT NULL UNIQUE
);
CREATE TRIGGER hire_wallet_immutable BEFORE UPDATE OR DELETE ON vendor_hire_wallets
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TRIGGER hire_collection_immutable BEFORE UPDATE OR DELETE ON vendor_hire_collections
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
ALTER VIEW provider_earning_references RENAME TO provider_nonhire_references;
CREATE VIEW provider_earning_references AS
 SELECT * FROM provider_nonhire_references
 UNION ALL
 SELECT r.id,e.workspace_id,'VENDOR',a.wallet_ref,r.payment_quote,c.intent_ref,c.allocation_ref
 FROM vendor_hire_wallets a JOIN vendor_rentals r ON r.id=a.rental_id
 JOIN vendor_equipment e ON e.id=r.equipment_id
 LEFT JOIN vendor_hire_collections c USING(rental_id)
 WHERE r.payment_quote=r.id AND r.buyer_ref<>r.id
 UNION ALL
 SELECT i.rental_id,s.workspace_id,'VENDOR',i.wallet_ref,s.command_id,c.intent_id,c.allocation_id
 FROM managed_rental_invoices i JOIN managed_supply_requests s ON s.id=i.request_id
 LEFT JOIN managed_rental_decisions c ON c.rental_id=i.rental_id AND c.action='CONFIRM_RENTAL'
 WHERE s.command_id=(i.invoice->>'command_id')::uuid;
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_hire_wallets) THEN RAISE EXCEPTION 'retain rental wallet authorities'; END IF;
END $$;
-- +goose StatementEnd
DROP VIEW provider_earning_references;
ALTER VIEW provider_nonhire_references RENAME TO provider_earning_references;
DROP TABLE vendor_hire_collections,vendor_hire_wallets;
