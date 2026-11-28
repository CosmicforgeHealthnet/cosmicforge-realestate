-- +goose Up
-- Follow-up work owed to property-manager-service for a manager agreement
-- (PM spec PM-04, J06), retried by the worker until done. Additive only.
--   AMENDMENT: once both parties accepted, the organisation applies the
--     change to its canonical manager assignments (added properties get
--     PROPOSED assignments that go through the governed ACTIVATE; removed
--     properties' assignments are revoked); the worker then reports it so PM
--     can make the new version effective.
--   TERMINATION: after the organisation revoked the assignments (access
--     ends here at once), the worker records the termination at PM.
CREATE TABLE manager_agreement_tasks (
 id uuid PRIMARY KEY CHECK(substring(id::text,15,1)='7'),
 organisation_id uuid NOT NULL REFERENCES organisations(id),
 pm_agreement_id uuid NOT NULL,
 kind text NOT NULL CHECK(kind IN ('AMENDMENT','TERMINATION')),
 pm_amendment_id uuid,
 reason text NOT NULL DEFAULT '' CHECK(length(reason)<=500),
 created_by uuid NOT NULL REFERENCES business_accounts(id),
 state text NOT NULL DEFAULT 'OPEN' CHECK(state IN ('OPEN','DONE')),
 outcome text NOT NULL DEFAULT '' CHECK(length(outcome)<=40),
 applied_at timestamptz,
 attempts integer NOT NULL DEFAULT 0 CHECK(attempts>=0),
 next_attempt_at timestamptz NOT NULL DEFAULT now(),
 last_error text NOT NULL DEFAULT '' CHECK(length(last_error)<=300),
 created_at timestamptz NOT NULL DEFAULT now(),
 done_at timestamptz,
 CHECK((kind='AMENDMENT')=(pm_amendment_id IS NOT NULL))
);
CREATE UNIQUE INDEX manager_agreement_tasks_amendment_uniq ON manager_agreement_tasks(organisation_id,pm_amendment_id) WHERE kind='AMENDMENT';
CREATE UNIQUE INDEX manager_agreement_tasks_termination_uniq ON manager_agreement_tasks(organisation_id,pm_agreement_id) WHERE kind='TERMINATION';
CREATE INDEX manager_agreement_tasks_due_idx ON manager_agreement_tasks(next_attempt_at) WHERE state='OPEN';

-- +goose Down
DROP TABLE manager_agreement_tasks;
