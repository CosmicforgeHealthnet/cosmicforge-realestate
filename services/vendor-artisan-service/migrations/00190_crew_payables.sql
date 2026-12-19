-- +goose Up
-- One approved assignment can generate only one independently paid obligation.
-- Neither the booking nor an employee payout are balances in this database.
CREATE TABLE artisan_crew_payments(
 id uuid PRIMARY KEY REFERENCES provider_commercial_invoices,
 timesheet_id uuid NOT NULL UNIQUE REFERENCES artisan_labour_obligations(timesheet_id),
 company_authority uuid NOT NULL REFERENCES artisan_booking_payments,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces,
 member_id uuid NOT NULL REFERENCES provider_staff,
 worker_id uuid NOT NULL REFERENCES domain_accounts,
 wallet_ref uuid NOT NULL,
 terms jsonb NOT NULL,
 terms_digest text NOT NULL CHECK(length(terms_digest)=64),
 approved_terms jsonb NOT NULL,
 state text NOT NULL CHECK(state IN ('PREPARED','AUTHORIZED','PENDING','FUNDED','RELEASED','FAILED','REVIEW','REFUNDED')),
 authorized_by uuid,authorized_at timestamptz,
 intent_ref uuid UNIQUE,allocation_ref uuid UNIQUE,
 refunded_minor bigint NOT NULL DEFAULT 0,released_minor bigint NOT NULL DEFAULT 0,
 version bigint NOT NULL DEFAULT 1,next_check timestamptz NOT NULL DEFAULT now(),
 checked_at timestamptz,
 FOREIGN KEY(workspace_id,authorized_by) REFERENCES provider_workspace_memberships(workspace_id,account_id),
 CHECK(worker_id IS DISTINCT FROM authorized_by),
 CHECK(id=(terms->>'payment_id')::uuid AND timesheet_id=(terms->>'timesheet_id')::uuid
 AND worker_id=(terms->>'worker_id')::uuid AND company_authority=(terms->>'company_authority_id')::uuid),
 CHECK((authorized_by IS NOT NULL)=(authorized_at IS NOT NULL)),
 CHECK(state IN ('PREPARED','FAILED') OR authorized_at IS NOT NULL),
 CHECK(state NOT IN ('FUNDED','RELEASED','REFUNDED') OR intent_ref IS NOT NULL),
 CHECK(state NOT IN ('FUNDED','RELEASED') OR allocation_ref IS NOT NULL),
 CHECK(allocation_ref IS NULL OR intent_ref IS NOT NULL),
 CHECK(refunded_minor BETWEEN 0 AND (terms->>'amount_minor')::bigint),
 CHECK(released_minor BETWEEN 0 AND (terms->>'amount_minor')::bigint-(terms->>'tax_minor')::bigint-(terms->>'fee_minor')::bigint)
);
CREATE INDEX crew_payment_due ON artisan_crew_payments(next_check);
-- +goose StatementBegin
DO $$
BEGIN
 EXECUTE 'CREATE VIEW provider_external_crew_sources AS ' || pg_get_viewdef('provider_commercial_sources'::regclass);
END $$;
-- +goose StatementEnd
CREATE OR REPLACE VIEW provider_commercial_sources AS
 SELECT s.source,s.source_id,s.workspace_id,s.role,s.direction,s.warehouse_id,s.source_state,s.eligible,
 s.lines,s.amount_minor,s.tax_minor,s.discount_minor,s.deposit_minor,s.fee_minor,
 CASE WHEN p.state IN ('FUNDED','RELEASED','REFUNDED') THEN s.amount_minor ELSE s.verified_minor END verified_minor,
 s.cash_minor,coalesce(p.refunded_minor,s.refunded_minor) refunded_minor,s.inventory_cost_minor,coalesce(p.id,s.payment_ref) payment_ref
 FROM provider_external_crew_sources s
 LEFT JOIN artisan_crew_payments p ON s.source='CREW' AND s.source_id=p.timesheet_id;
ALTER VIEW provider_open_commitments RENAME TO provider_before_crew_payments;
CREATE VIEW provider_open_commitments AS
 SELECT * FROM provider_before_crew_payments
 UNION ALL SELECT workspace_id,'ARTISAN','CREW_PAYMENT',id FROM artisan_crew_payments
 WHERE state IN ('PREPARED','AUTHORIZED','PENDING','FUNDED','REVIEW');
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_crew_payments) THEN RAISE EXCEPTION 'retain approved crew payables'; END IF;
 EXECUTE 'CREATE OR REPLACE VIEW provider_commercial_sources AS ' || pg_get_viewdef('provider_external_crew_sources'::regclass);
END $$;
-- +goose StatementEnd
DROP VIEW provider_open_commitments;
ALTER VIEW provider_before_crew_payments RENAME TO provider_open_commitments;
DROP VIEW provider_external_crew_sources;
DROP TABLE artisan_crew_payments;
