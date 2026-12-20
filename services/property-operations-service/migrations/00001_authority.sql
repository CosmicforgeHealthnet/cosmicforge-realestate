-- +goose Up
CREATE SCHEMA property_operations;

CREATE TABLE property_operations.accounts (
    id uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    state text NOT NULL CHECK (state IN ('ACTIVE','RESTRICTED','SUSPENDED','CLOSED')),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now()
);

-- The old identifier is qualified even when two origins contain identical UUIDs.
CREATE TABLE property_operations.account_origins (
    origin text NOT NULL CHECK (origin IN ('OWNER','BUSINESS')),
    source_account_id uuid NOT NULL CHECK (substring(source_account_id::text,15,1)='7'),
    account_id uuid REFERENCES property_operations.accounts(id),
    state text NOT NULL CHECK (state IN ('UNLINKED','QUARANTINED','LINKED')),
    evidence_ref uuid,
    PRIMARY KEY (origin,source_account_id),
    CHECK ((state='LINKED') = (account_id IS NOT NULL AND evidence_ref IS NOT NULL)),
    CHECK ((account_id IS NULL) = (evidence_ref IS NULL))
);
CREATE INDEX account_origins_linked ON property_operations.account_origins(account_id)
    WHERE state='LINKED';

CREATE TABLE property_operations.legal_parties (
    id uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    kind text NOT NULL CHECK (kind IN ('INDIVIDUAL','BUSINESS')),
    person_id uuid REFERENCES property_operations.accounts(id),
    state text NOT NULL CHECK (state IN ('PENDING','VERIFIED','RESTRICTED','CLOSED')),
    verification_ref uuid,
    UNIQUE (id,kind),
    UNIQUE (person_id),
    CHECK ((kind='INDIVIDUAL') = (person_id IS NOT NULL)),
    CHECK (state<>'VERIFIED' OR verification_ref IS NOT NULL)
);
CREATE TABLE property_operations.workspaces (
    id uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    kind text NOT NULL CHECK (kind IN ('INDIVIDUAL','BUSINESS')),
    party_id uuid NOT NULL,
    name text NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 160),
    state text NOT NULL CHECK (state IN ('PENDING','ACTIVE','RESTRICTED','CLOSED')),
    legacy_organisation_id uuid UNIQUE,
    FOREIGN KEY (party_id,kind) REFERENCES property_operations.legal_parties(id,kind),
    CHECK (kind='BUSINESS' OR legacy_organisation_id IS NULL)
);
CREATE UNIQUE INDEX one_individual_workspace ON property_operations.workspaces(party_id) WHERE kind='INDIVIDUAL';

CREATE TABLE property_operations.memberships (
    workspace_id uuid NOT NULL REFERENCES property_operations.workspaces(id),
    account_id uuid NOT NULL REFERENCES property_operations.accounts(id),
    role text NOT NULL CHECK (role IN ('OWNER','REPRESENTATIVE','STAFF')),
    state text NOT NULL CHECK (state IN ('INVITED','ACTIVE','REVOKED')),
    expires_at timestamptz,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    PRIMARY KEY (workspace_id,account_id)
);
CREATE INDEX po_account_memberships ON property_operations.memberships(account_id,workspace_id) WHERE state='ACTIVE';

-- Access tokens must name a live session. Sessions are independent of workspace
-- membership, which is checked again for each workspace-scoped operation.
CREATE TABLE property_operations.sessions (
    id uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    account_id uuid NOT NULL REFERENCES property_operations.accounts(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    CHECK (expires_at>created_at)
);
CREATE INDEX po_active_sessions ON property_operations.sessions(account_id) WHERE revoked_at IS NULL;

-- This registry is the identity of the property. Title, inventory and legal
-- operational detail remain versioned in the bounded contexts.
CREATE TABLE property_operations.properties (
    id uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    state text NOT NULL CHECK (state IN ('DRAFT','VERIFIED','RESTRICTED','ARCHIVED')),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE property_operations.property_origins (
    origin text NOT NULL CHECK (origin IN ('OWNER','BUSINESS')),
    source_property_id uuid NOT NULL,
    property_id uuid NOT NULL REFERENCES property_operations.properties(id),
    review_ref uuid,
    PRIMARY KEY (origin,source_property_id)
);
CREATE INDEX po_property_origins ON property_operations.property_origins(property_id);

CREATE TABLE property_operations.property_workspace_grants (
    property_id uuid NOT NULL REFERENCES property_operations.properties(id),
    workspace_id uuid NOT NULL REFERENCES property_operations.workspaces(id),
    authority_ref uuid NOT NULL,
    state text NOT NULL CHECK (state IN ('ACTIVE','REVOKED')),
    expires_at timestamptz,
    PRIMARY KEY (property_id,workspace_id)
);
CREATE INDEX po_workspace_properties ON property_operations.property_workspace_grants(workspace_id,property_id) WHERE state='ACTIVE';

-- Make collision candidates reviewable without granting access or rewriting
-- the original qualified references.
CREATE TABLE property_operations.property_match_reviews (
    left_property_id uuid NOT NULL REFERENCES property_operations.properties(id),
    right_property_id uuid NOT NULL REFERENCES property_operations.properties(id),
    state text NOT NULL CHECK (state IN ('OPEN','REJECTED','VERIFIED')),
    evidence_ref uuid,
    decided_at timestamptz,
    PRIMARY KEY (left_property_id,right_property_id),
    CHECK (left_property_id<right_property_id),
    CHECK ((state='OPEN') = (decided_at IS NULL)),
    CHECK (state<>'VERIFIED' OR evidence_ref IS NOT NULL)
);

-- +goose Down
-- +goose StatementBegin
DO $guard$
BEGIN
    IF EXISTS (SELECT FROM property_operations.accounts)
        OR EXISTS (SELECT FROM property_operations.account_origins)
        OR EXISTS (SELECT FROM property_operations.legal_parties)
        OR EXISTS (SELECT FROM property_operations.properties) THEN
        RAISE EXCEPTION 'Property Operations contains authority records; use verified recovery';
    END IF;
END
$guard$;
-- +goose StatementEnd
DROP TABLE property_operations.property_match_reviews,
    property_operations.property_workspace_grants,
    property_operations.property_origins,
    property_operations.properties,
    property_operations.sessions,
    property_operations.memberships,
    property_operations.workspaces,
    property_operations.legal_parties,
    property_operations.account_origins,
    property_operations.accounts;
DROP SCHEMA property_operations;
