-- +goose Up
-- The organisation's payments of manager fees (PM-11, approved design
-- 2026-11-28). The fee obligation and its amount live in
-- property-manager-service; money, the locked quote, the collection, the
-- allocation and the release live in payment-service. This table keeps the
-- organisation's references and the worker's progress: CHECKOUT_PENDING ->
-- COLLECTED -> ALLOCATED -> RELEASED, or FAILED (the fee is payable again)
-- or REVIEW_REQUIRED (the assignment ended before release). Additive only.
CREATE TABLE manager_fee_payments (
 id uuid PRIMARY KEY CHECK(substring(id::text,15,1)='7'),
 organisation_id uuid NOT NULL REFERENCES organisations(id),
 obligation_id uuid NOT NULL,
 pm_agreement_id uuid NOT NULL,
 agreement_version_id uuid NOT NULL,
 assignment_id uuid NOT NULL,
 property_id uuid NOT NULL,
 component_ref text NOT NULL CHECK(length(component_ref) BETWEEN 1 AND 128),
 component_kind text NOT NULL CHECK(component_kind IN ('MANAGER_FEE','SERVICE','INSPECTION','BOOKING')),
 business_ref text NOT NULL UNIQUE,
 quote_id uuid NOT NULL UNIQUE,
 intent_id uuid NOT NULL UNIQUE,
 checkout_url text,
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 net_minor bigint CHECK(net_minor IS NULL OR (net_minor>0 AND net_minor<=amount_minor)),
 currency text NOT NULL CHECK(currency~'^[A-Z]{3}$'),
 policy_id uuid NOT NULL,
 policy_version text NOT NULL,
 commission_bps integer NOT NULL CHECK(commission_bps BETWEEN 0 AND 10000),
 legal_entity text NOT NULL,
 beneficiary_role text NOT NULL CHECK(beneficiary_role IN ('MANAGER','MANAGEMENT_COMPANY')),
 beneficiary_account_id uuid NOT NULL,
 beneficiary_wallet_id uuid NOT NULL,
 period_start date NOT NULL,
 period_end date NOT NULL,
 authority_id uuid,
 allocation_id uuid,
 line_id uuid,
 state text NOT NULL CHECK(state IN ('CHECKOUT_PENDING','COLLECTED','ALLOCATED','RELEASED','FAILED','REVIEW_REQUIRED')),
 reason_code text CHECK(reason_code IS NULL OR reason_code~'^[A-Z][A-Z0-9_]{1,63}$'),
 attempts integer NOT NULL DEFAULT 0 CHECK(attempts>=0),
 next_attempt_at timestamptz NOT NULL DEFAULT now(),
 created_by uuid NOT NULL REFERENCES business_accounts(id),
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(organisation_id,assignment_id) REFERENCES manager_assignment_refs(organisation_id,id)
);
CREATE INDEX manager_fee_payments_obligation_idx ON manager_fee_payments(organisation_id,obligation_id,created_at DESC);
CREATE UNIQUE INDEX manager_fee_payments_open_uniq ON manager_fee_payments(obligation_id) WHERE state IN ('CHECKOUT_PENDING','COLLECTED','ALLOCATED');
CREATE INDEX manager_fee_payments_due_idx ON manager_fee_payments(next_attempt_at) WHERE state IN ('CHECKOUT_PENDING','COLLECTED','ALLOCATED');

-- +goose Down
DROP TABLE manager_fee_payments;
