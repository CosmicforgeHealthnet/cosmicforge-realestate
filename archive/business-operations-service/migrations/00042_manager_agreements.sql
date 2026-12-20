-- +goose Up
-- Manager assignments created from a property-manager-service agreement
-- (PM spec PM-04). The organisation found the manager through discovery and
-- appointed them at the published price; the agreement (terms, digest,
-- acceptances) lives in property-manager-service. Each link ties one
-- canonical manager_assignment record to that agreement and tracks the
-- binding back to property-manager-service. The worker re-binds whenever the
-- assignment state differs from the last state PM recorded (PROPOSED while
-- the EXTERNAL_MANAGER_ACCESS approval is pending, ACTIVE once activated,
-- then SUSPENDED/REVOKED/TERMINATED/EXPIRED). Additive only.
CREATE TABLE manager_agreement_links (
 id uuid PRIMARY KEY CHECK(substring(id::text,15,1)='7'),
 organisation_id uuid NOT NULL REFERENCES organisations(id),
 pm_agreement_id uuid NOT NULL,
 pm_appointment_id uuid NOT NULL,
 pm_quote_id uuid NOT NULL,
 property_id uuid NOT NULL,
 assignment_id uuid NOT NULL,
 bound_state text CHECK(bound_state IS NULL OR bound_state IN ('PROPOSED','ACTIVE','EXPIRING','SUSPENDED','REVOKED','TERMINATED','EXPIRED')),
 bind_attempts integer NOT NULL DEFAULT 0 CHECK(bind_attempts>=0),
 next_attempt_at timestamptz NOT NULL DEFAULT now(),
 last_error text NOT NULL DEFAULT '' CHECK(length(last_error)<=300),
 created_by uuid NOT NULL REFERENCES business_accounts(id),
 created_at timestamptz NOT NULL DEFAULT now(),
 bound_at timestamptz,
 UNIQUE(organisation_id,assignment_id),
 UNIQUE(organisation_id,pm_agreement_id,property_id),
 FOREIGN KEY(organisation_id,assignment_id) REFERENCES manager_assignment_refs(organisation_id,id)
);
CREATE INDEX manager_agreement_links_due_idx ON manager_agreement_links(next_attempt_at);

-- +goose Down
SELECT 1;
