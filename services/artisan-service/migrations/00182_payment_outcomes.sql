-- +goose Up
-- Only references issued and recorded by Provider may receive an outcome.
-- Distinct wallet assignments on the same checkout remain separate.
CREATE VIEW provider_earning_references AS
 SELECT a.order_id authority_id,o.workspace_id,'VENDOR'::text role,a.wallet_ref,p.quote_ref,p.intent_ref,p.allocation_ref
 FROM vendor_order_authorities a JOIN vendor_seller_orders o ON o.id=a.order_id
 JOIN vendor_payment_operations p ON p.hold_id=o.hold_id
 UNION ALL
 SELECT x.booking_id,coalesce(partner.installer,p.workspace_id),'ARTISAN',x.wallet_ref,b.quote_ref,b.intent_ref,b.allocation_ref
 FROM provider_mixed_checkouts x JOIN provider_mixed_packages p ON p.id=x.package_id
 LEFT JOIN provider_package_partners partner ON partner.package_id=p.id
 JOIN vendor_payment_operations b ON b.hold_id=x.hold_id WHERE x.wallet_ref IS NOT NULL AND x.booking_id IS NOT NULL
 UNION ALL
 SELECT a.payment_id,o.workspace_id,'VENDOR',a.wallet_ref,a.payment_id,a.intent_ref,a.allocation_ref
 FROM vendor_factory_advances a JOIN vendor_custom_orders o ON o.id=a.order_id WHERE a.retired_at IS NULL
 UNION ALL
 SELECT id,workspace_id,'ARTISAN',wallet_ref,id,intent_ref,allocation_ref FROM artisan_booking_payments WHERE terms_digest IS NOT NULL
 UNION ALL
 SELECT id,workspace_id,'VENDOR',wallet_ref,id,intent_ref,allocation_ref FROM vendor_pos_charges WHERE wallet_ref IS NOT NULL AND terms_digest IS NOT NULL;
CREATE TABLE provider_earning_outcomes(
 authority_id uuid PRIMARY KEY,
 next_check timestamptz NOT NULL DEFAULT now(),
 generation bigint NOT NULL DEFAULT 0,
 attempts int NOT NULL DEFAULT 0,
 checked_at timestamptz,
 snapshot jsonb,
 CHECK((snapshot IS NULL)=(checked_at IS NULL)),
 CHECK(snapshot IS NULL OR (snapshot->>'authority_id')::uuid=authority_id)
);
CREATE INDEX earning_outcomes_due ON provider_earning_outcomes(next_check);
CREATE INDEX earning_outcome_lines ON provider_earning_outcomes USING gin((snapshot->'lines') jsonb_path_ops);
-- Correlation only. The original amount and any state in an incoming event
-- are never applied. Decisions and reversals can arrive without an intent.
CREATE TABLE provider_payment_correlations(
 kind text NOT NULL CHECK(kind IN ('refund','payout','financial_case')),
 aggregate_id uuid NOT NULL,
 authority_id uuid NOT NULL REFERENCES provider_earning_outcomes,
 PRIMARY KEY(kind,aggregate_id,authority_id)
);
INSERT INTO provider_earning_outcomes(authority_id)
 SELECT authority_id FROM provider_earning_references WHERE allocation_ref IS NOT NULL;
-- +goose Down
DROP TABLE provider_payment_correlations,provider_earning_outcomes;
DROP VIEW provider_earning_references;
