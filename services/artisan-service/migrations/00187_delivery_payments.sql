-- +goose Up
-- The adapter must pin a verified company and contract to the signed quote.
-- Existing deliveries without that designation remain external payables.
ALTER TABLE vendor_transport_jobs ADD COLUMN carrier_contract jsonb,
 ADD CHECK(carrier_contract IS NULL OR (terms->>'mode'='KARRYAM' AND quote_ref IS NOT NULL AND fee_minor>0
 AND carrier_contract ?& ARRAY['workspace_id','service_id','service_version','contract_ref','tax_minor']
 AND (carrier_contract->>'tax_minor')::bigint BETWEEN 0 AND fee_minor-1));
-- +goose StatementBegin
CREATE FUNCTION protect_carrier_contract() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.carrier_contract IS DISTINCT FROM OLD.carrier_contract AND NOT(OLD.state='QUOTING' AND NEW.state='QUOTED')
 THEN RAISE EXCEPTION 'a carrier contract must be pinned in the original quote'; END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER carrier_contract_guard BEFORE UPDATE ON vendor_transport_jobs FOR EACH ROW EXECUTE FUNCTION protect_carrier_contract();

CREATE TABLE provider_delivery_payments(
 id uuid PRIMARY KEY REFERENCES provider_commercial_invoices,
 job_id uuid NOT NULL UNIQUE REFERENCES vendor_transport_jobs,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces,
 carrier_id uuid NOT NULL REFERENCES provider_workspaces,
 approved_by uuid NOT NULL,
 wallet_ref uuid NOT NULL,
 payer_ref uuid NOT NULL,
 terms jsonb NOT NULL,
 terms_digest text NOT NULL CHECK(length(terms_digest)=64),
 approved_terms jsonb NOT NULL,
 state text NOT NULL CHECK(state IN ('PREPARED','AUTHORIZED','PENDING','FUNDED','RELEASED','FAILED','REVIEW','REFUNDED')),
 authorized_by uuid,authorized_at timestamptz,
 intent_ref uuid UNIQUE,allocation_ref uuid UNIQUE,
 refunded_minor bigint NOT NULL DEFAULT 0,released_minor bigint NOT NULL DEFAULT 0,
 version bigint NOT NULL DEFAULT 1,next_check timestamptz NOT NULL DEFAULT now(),
 checked_at timestamptz,
 FOREIGN KEY(carrier_id,approved_by) REFERENCES provider_workspace_memberships(workspace_id,account_id),
 FOREIGN KEY(workspace_id,authorized_by) REFERENCES provider_workspace_memberships(workspace_id,account_id),
 CHECK(carrier_id<>workspace_id AND approved_by IS DISTINCT FROM authorized_by),
 CHECK(id=(terms->>'invoice_id')::uuid AND id=(terms->>'payment_id')::uuid AND job_id=(terms->>'job_id')::uuid AND carrier_id=(terms->>'carrier_workspace_id')::uuid),
 CHECK((authorized_by IS NOT NULL)=(authorized_at IS NOT NULL)),
 CHECK(state IN ('PREPARED','FAILED') OR authorized_at IS NOT NULL),
 CHECK(state NOT IN ('FUNDED','RELEASED','REFUNDED') OR intent_ref IS NOT NULL),
 CHECK(state NOT IN ('FUNDED','RELEASED') OR allocation_ref IS NOT NULL),
 CHECK(allocation_ref IS NULL OR intent_ref IS NOT NULL),
 CHECK(refunded_minor BETWEEN 0 AND (terms->>'amount_minor')::bigint),
 CHECK(released_minor BETWEEN 0 AND (terms->>'amount_minor')::bigint-(terms->>'tax_minor')::bigint-(terms->>'fee_minor')::bigint)
);
CREATE INDEX provider_delivery_due ON provider_delivery_payments(next_check);
-- +goose StatementBegin
DO $$
BEGIN
 EXECUTE 'CREATE VIEW provider_external_freight_sources AS ' || pg_get_viewdef('provider_commercial_sources'::regclass);
END $$;
-- +goose StatementEnd
CREATE OR REPLACE VIEW provider_commercial_sources AS
 SELECT s.source,s.source_id,s.workspace_id,s.role,s.direction,s.warehouse_id,s.source_state,s.eligible,
 s.lines,s.amount_minor,coalesce((j.carrier_contract->>'tax_minor')::bigint,s.tax_minor) tax_minor,
 s.discount_minor,s.deposit_minor,s.fee_minor,
 CASE WHEN p.state IN ('FUNDED','RELEASED','REFUNDED') THEN s.amount_minor ELSE s.verified_minor END verified_minor,
 s.cash_minor,coalesce(p.refunded_minor,s.refunded_minor) refunded_minor,s.inventory_cost_minor,coalesce(p.id,s.payment_ref) payment_ref
 FROM provider_external_freight_sources s
 LEFT JOIN vendor_transport_jobs j ON s.source='DELIVERY' AND j.id=s.source_id
 LEFT JOIN provider_delivery_payments p ON p.job_id=j.id;
ALTER VIEW provider_open_commitments RENAME TO provider_before_freight;
CREATE VIEW provider_open_commitments AS
 SELECT * FROM provider_before_freight
 UNION ALL SELECT workspace_id,'VENDOR','DELIVERY_PAYMENT',id FROM provider_delivery_payments WHERE state IN ('PREPARED','AUTHORIZED','PENDING','FUNDED','REVIEW')
 UNION ALL SELECT carrier_id,'ARTISAN','FREIGHT_EARNINGS',id FROM provider_delivery_payments WHERE state IN ('PREPARED','AUTHORIZED','PENDING','FUNDED','REVIEW');
ALTER VIEW provider_earning_references RENAME TO provider_noncarrier_references;
CREATE VIEW provider_earning_references AS
 SELECT * FROM provider_noncarrier_references
 UNION ALL SELECT id,carrier_id,'ARTISAN',wallet_ref,id,intent_ref,allocation_ref FROM provider_delivery_payments WHERE allocation_ref IS NOT NULL;
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_transport_jobs WHERE carrier_contract IS NOT NULL) OR EXISTS(SELECT FROM provider_delivery_payments)
 THEN RAISE EXCEPTION 'retain signed freight terms and original collection references'; END IF;
 EXECUTE 'CREATE OR REPLACE VIEW provider_commercial_sources AS ' || pg_get_viewdef('provider_external_freight_sources'::regclass);
END $$;
-- +goose StatementEnd
DROP VIEW provider_earning_references;
ALTER VIEW provider_noncarrier_references RENAME TO provider_earning_references;
DROP VIEW provider_open_commitments;
ALTER VIEW provider_before_freight RENAME TO provider_open_commitments;
DROP VIEW provider_external_freight_sources;
DROP TABLE provider_delivery_payments;
DROP TRIGGER carrier_contract_guard ON vendor_transport_jobs;
DROP FUNCTION protect_carrier_contract();
ALTER TABLE vendor_transport_jobs DROP COLUMN carrier_contract;
