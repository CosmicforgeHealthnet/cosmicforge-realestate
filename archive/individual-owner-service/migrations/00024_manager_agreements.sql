-- +goose Up
-- Manager assignments created from a property-manager-service agreement.
-- The manager was found through discovery and appointed at the published
-- price; the agreement (terms, digest, acceptances) lives in
-- property-manager-service. This table links the canonical assignment to
-- that agreement and tracks the binding back to property-manager-service,
-- which the worker retries until it is recorded.
CREATE TABLE manager_agreement_links (
    id                 uuid PRIMARY KEY,
    pm_agreement_id    uuid        NOT NULL,
    pm_appointment_id  uuid        NOT NULL,
    pm_quote_id        uuid        NOT NULL,
    property_id        uuid        NOT NULL REFERENCES properties (id),
    assignment_id      uuid        NOT NULL UNIQUE REFERENCES manager_assignments (id),
    firm_id            uuid,
    bind_state         text        NOT NULL DEFAULT 'PENDING' CHECK (bind_state IN ('PENDING','BOUND')),
    bind_attempts      integer     NOT NULL DEFAULT 0 CHECK (bind_attempts >= 0),
    last_error         text,
    created_at         timestamptz NOT NULL,
    bound_at           timestamptz,
    UNIQUE (pm_agreement_id, property_id)
);
CREATE INDEX manager_agreement_links_pending_idx ON manager_agreement_links (created_at) WHERE bind_state = 'PENDING';

-- +goose Down
DROP TABLE manager_agreement_links;
