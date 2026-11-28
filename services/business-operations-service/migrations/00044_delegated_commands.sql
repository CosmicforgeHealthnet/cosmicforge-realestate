-- +goose Up
-- PM-05: typed delegated commands from property-manager-service and the
-- approval requests the organisation decides (PM spec §§8, 14, 22).
-- Business stays the authority: every command is re-authorized against the
-- live manager_assignment (counterparty, state, term, property, delegated
-- capability) in the transaction that applies it. One receipt per command id
-- makes a resend safe and lets property-manager-service read the outcome
-- back. Additive only.
CREATE TABLE delegated_command_receipts (
 organisation_id uuid NOT NULL REFERENCES organisations(id),
 command_id uuid NOT NULL,
 assignment_id uuid NOT NULL,
 property_id uuid NOT NULL,
 manager_account_id uuid NOT NULL,
 performed_by uuid,
 action text NOT NULL CHECK(length(action) BETWEEN 3 AND 64),
 capability text NOT NULL CHECK(length(capability) BETWEEN 3 AND 64),
 digest text NOT NULL CHECK(digest ~ '^[0-9a-f]{64}$'),
 approval_id uuid,
 state text NOT NULL CHECK(state IN ('COMMITTED','DENIED','CONFLICT')),
 reason_code text NOT NULL DEFAULT '' CHECK(length(reason_code)<=80),
 message text NOT NULL DEFAULT '' CHECK(length(message)<=500),
 result jsonb,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(organisation_id,command_id),
 FOREIGN KEY(organisation_id,assignment_id) REFERENCES manager_assignment_refs(organisation_id,id)
);
CREATE INDEX delegated_command_receipts_assignment_idx ON delegated_command_receipts(organisation_id,assignment_id,created_at DESC);

CREATE TABLE manager_approval_requests (
 id uuid PRIMARY KEY CHECK(substring(id::text,15,1)='7'),
 organisation_id uuid NOT NULL REFERENCES organisations(id),
 assignment_id uuid NOT NULL,
 property_id uuid NOT NULL,
 manager_account_id uuid NOT NULL,
 performed_by uuid,
 action text NOT NULL CHECK(length(action) BETWEEN 3 AND 64),
 payload jsonb NOT NULL,
 digest text NOT NULL CHECK(digest ~ '^[0-9a-f]{64}$'),
 amount_minor bigint CHECK(amount_minor IS NULL OR amount_minor>=0),
 currency text CHECK(currency IS NULL OR currency ~ '^[A-Z]{3}$'),
 summary text NOT NULL CHECK(length(summary) BETWEEN 3 AND 500),
 state text NOT NULL DEFAULT 'PENDING' CHECK(state IN ('PENDING','APPROVED','REJECTED','EXPIRED','USED')),
 decided_by uuid REFERENCES business_accounts(id),
 decided_at timestamptz,
 decision_note text NOT NULL DEFAULT '' CHECK(length(decision_note)<=1000),
 expires_at timestamptz NOT NULL,
 version bigint NOT NULL DEFAULT 1 CHECK(version>0),
 created_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(organisation_id,assignment_id) REFERENCES manager_assignment_refs(organisation_id,id)
);
CREATE INDEX manager_approval_requests_property_idx ON manager_approval_requests(organisation_id,property_id,created_at DESC);

-- +goose Down
DROP TABLE manager_approval_requests;
DROP TABLE delegated_command_receipts;
