-- +goose Up
-- PM-02 manager firms, staff, scoped authority and capacity (spec §§8-9, §19).
--
-- A firm is administered by its members within their role; nobody can grant
-- a capability they do not hold. Membership and grants are read live on every
-- request, so revocation takes effect immediately. Capacity belongs either to
-- an independent manager account or to a firm (never both), so firm and staff
-- capacity are never double counted.

CREATE TABLE manager_firms (
    id                   uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    legal_name           text        NOT NULL CHECK (length(legal_name) BETWEEN 2 AND 200),
    trading_name         text        NOT NULL DEFAULT '' CHECK (length(trading_name) <= 200),
    registration_number  text        NOT NULL CHECK (length(registration_number) BETWEEN 2 AND 64),
    country_code         text        NOT NULL CHECK (country_code ~ '^[A-Z]{2}$'),
    state                text        NOT NULL DEFAULT 'DRAFT' CHECK (state IN ('DRAFT','KYB_PENDING','ACTIVE','SUSPENDED','CLOSED')),
    created_by           uuid        NOT NULL REFERENCES domain_accounts(id),
    version              bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    UNIQUE (country_code, registration_number)
);

CREATE TABLE firm_branches (
    id           uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    firm_id      uuid        NOT NULL REFERENCES manager_firms(id),
    name         text        NOT NULL CHECK (length(name) BETWEEN 2 AND 120),
    region_code  text        NOT NULL CHECK (region_code ~ '^[A-Z]{2}(-[A-Z0-9]{1,3})?$'),
    city         text        NOT NULL DEFAULT '' CHECK (length(city) <= 120),
    active       boolean     NOT NULL DEFAULT true,
    version      bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX firm_branches_name_uniq ON firm_branches (firm_id, lower(name));

CREATE TABLE firm_teams (
    id          uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    firm_id     uuid        NOT NULL REFERENCES manager_firms(id),
    branch_id   uuid        REFERENCES firm_branches(id),
    name        text        NOT NULL CHECK (length(name) BETWEEN 2 AND 120),
    active      boolean     NOT NULL DEFAULT true,
    version     bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX firm_teams_name_uniq ON firm_teams (firm_id, lower(name));

-- System roles are seeded per firm; custom roles carry a capability subset.
CREATE TABLE firm_roles (
    id                    uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    firm_id               uuid        NOT NULL REFERENCES manager_firms(id),
    key                   text        NOT NULL CHECK (key ~ '^[A-Z][A-Z0-9_]{1,63}$'),
    name                  text        NOT NULL CHECK (length(name) BETWEEN 2 AND 120),
    capabilities          text[]      NOT NULL DEFAULT '{}',
    all_mandates          boolean     NOT NULL DEFAULT false,
    approval_limit_minor  bigint      CHECK (approval_limit_minor IS NULL OR approval_limit_minor >= 0),
    currency              text        CHECK (currency IS NULL OR currency ~ '^[A-Z]{3}$'),
    system                boolean     NOT NULL DEFAULT false,
    version               bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    UNIQUE (firm_id, key),
    CHECK ((approval_limit_minor IS NULL) = (currency IS NULL))
);

-- Members are representatives (is_signatory) or staff, each with their own
-- PM account.
CREATE TABLE staff_memberships (
    id              uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    firm_id         uuid        NOT NULL REFERENCES manager_firms(id),
    account_id      uuid        NOT NULL REFERENCES domain_accounts(id),
    role_id         uuid        NOT NULL REFERENCES firm_roles(id),
    branch_id       uuid        REFERENCES firm_branches(id),
    team_id         uuid        REFERENCES firm_teams(id),
    state           text        NOT NULL DEFAULT 'ACTIVE' CHECK (state IN ('ACTIVE','SUSPENDED','REVOKED')),
    is_signatory    boolean     NOT NULL DEFAULT false,
    effective_from  timestamptz NOT NULL DEFAULT now(),
    effective_to    timestamptz,
    version         bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    revoked_at      timestamptz,
    revoked_by      uuid        REFERENCES domain_accounts(id),
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CHECK (effective_to IS NULL OR effective_to > effective_from)
);
CREATE UNIQUE INDEX staff_memberships_live_uniq ON staff_memberships (firm_id, account_id) WHERE state <> 'REVOKED';
CREATE INDEX staff_memberships_account_idx ON staff_memberships (account_id) WHERE state <> 'REVOKED';

CREATE TABLE staff_invitations (
    id           uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    firm_id      uuid        NOT NULL REFERENCES manager_firms(id),
    email        text        NOT NULL CHECK (email = lower(email) AND length(email) BETWEEN 3 AND 254),
    role_id      uuid        NOT NULL REFERENCES firm_roles(id),
    branch_id    uuid        REFERENCES firm_branches(id),
    team_id      uuid        REFERENCES firm_teams(id),
    token_hash   text        NOT NULL UNIQUE,
    state        text        NOT NULL DEFAULT 'PENDING' CHECK (state IN ('PENDING','ACCEPTED','REVOKED','EXPIRED')),
    expires_at   timestamptz NOT NULL,
    invited_by   uuid        NOT NULL REFERENCES domain_accounts(id),
    accepted_by  uuid        REFERENCES domain_accounts(id),
    accepted_at  timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX staff_invitations_pending_uniq ON staff_invitations (firm_id, email) WHERE state = 'PENDING';

-- Per-mandate operational grants for members whose role is not firm-wide.
CREATE TABLE staff_scope_grants (
    id              uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    firm_id         uuid        NOT NULL REFERENCES manager_firms(id),
    membership_id   uuid        NOT NULL REFERENCES staff_memberships(id),
    mandate_source  text        NOT NULL CHECK (mandate_source IN ('BUSINESS','OWNER')),
    mandate_id      uuid        NOT NULL,
    capabilities    text[]      NOT NULL CHECK (cardinality(capabilities) > 0),
    effective_from  timestamptz NOT NULL DEFAULT now(),
    effective_to    timestamptz,
    state           text        NOT NULL DEFAULT 'ACTIVE' CHECK (state IN ('ACTIVE','REVOKED')),
    granted_by      uuid        NOT NULL REFERENCES domain_accounts(id),
    revoked_by      uuid        REFERENCES domain_accounts(id),
    revoked_at      timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CHECK (effective_to IS NULL OR effective_to > effective_from)
);
CREATE INDEX staff_scope_grants_lookup_idx ON staff_scope_grants (membership_id, mandate_source, mandate_id) WHERE state = 'ACTIVE';

CREATE TABLE staff_shifts (
    id             uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    firm_id        uuid        NOT NULL REFERENCES manager_firms(id),
    membership_id  uuid        NOT NULL REFERENCES staff_memberships(id),
    starts_at      timestamptz NOT NULL,
    ends_at        timestamptz NOT NULL,
    kind           text        NOT NULL CHECK (kind IN ('REGULAR','ON_CALL','EMERGENCY','BACKUP')),
    state          text        NOT NULL DEFAULT 'SCHEDULED' CHECK (state IN ('SCHEDULED','CANCELLED')),
    created_by     uuid        NOT NULL REFERENCES domain_accounts(id),
    created_at     timestamptz NOT NULL DEFAULT now(),
    CHECK (ends_at > starts_at AND ends_at - starts_at <= interval '24 hours')
);
CREATE INDEX staff_shifts_member_idx ON staff_shifts (membership_id, starts_at) WHERE state = 'SCHEDULED';

-- Append-only history of membership, role and grant changes.
CREATE TABLE staff_assignment_history (
    id             uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    firm_id        uuid        NOT NULL REFERENCES manager_firms(id),
    membership_id  uuid        REFERENCES staff_memberships(id),
    change         text        NOT NULL CHECK (change ~ '^[A-Z][A-Z0-9_]{1,63}$'),
    details        jsonb       NOT NULL DEFAULT '{}'::jsonb,
    actor_id       uuid        NOT NULL REFERENCES domain_accounts(id),
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX staff_assignment_history_firm_idx ON staff_assignment_history (firm_id, created_at DESC);

-- +goose StatementBegin
CREATE FUNCTION staff_assignment_history_append_only() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    RAISE EXCEPTION 'staff_assignment_history is append-only';
END;
$fn$;
-- +goose StatementEnd
CREATE TRIGGER staff_assignment_history_no_update BEFORE UPDATE OR DELETE ON staff_assignment_history
    FOR EACH ROW EXECUTE FUNCTION staff_assignment_history_append_only();

CREATE TABLE capacity_rules (
    id                 uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    owner_type         text        NOT NULL CHECK (owner_type IN ('ACCOUNT','FIRM')),
    owner_id           uuid        NOT NULL,
    service_code       text        NOT NULL CHECK (service_code IN ('LONG_LET_MANAGEMENT','SHORT_LET_MANAGEMENT','COMMERCIAL_MANAGEMENT','LAND_MANAGEMENT','HOSPITALITY_OPERATIONS','INSPECTION')),
    property_category  text        NOT NULL CHECK (property_category IN ('RESIDENTIAL','COMMERCIAL','LAND','HOSPITALITY','MIXED')),
    region_code        text        NOT NULL CHECK (region_code ~ '^[A-Z]{2}(-[A-Z0-9]{1,3})?$'),
    max_units          integer     NOT NULL CHECK (max_units > 0 AND max_units <= 100000),
    active             boolean     NOT NULL DEFAULT true,
    version            bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_by         uuid        NOT NULL REFERENCES domain_accounts(id),
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX capacity_rules_active_uniq ON capacity_rules (owner_type, owner_id, service_code, property_category, region_code) WHERE active;

CREATE TABLE capacity_reservations (
    id          uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    rule_id     uuid        NOT NULL REFERENCES capacity_rules(id),
    units       integer     NOT NULL CHECK (units > 0),
    state       text        NOT NULL CHECK (state IN ('HELD','CONFIRMED','RELEASED','EXPIRED')),
    ref_type    text        NOT NULL CHECK (ref_type ~ '^[A-Z][A-Z0-9_]{1,63}$'),
    ref_id      uuid        NOT NULL,
    expires_at  timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (rule_id, ref_type, ref_id),
    CHECK (state <> 'HELD' OR expires_at IS NOT NULL)
);
CREATE INDEX capacity_reservations_live_idx ON capacity_reservations (rule_id) WHERE state IN ('HELD','CONFIRMED');

-- Firm-held mandates (set by PM-04 appointments made with a firm).
ALTER TABLE mandates ADD COLUMN firm_id uuid REFERENCES manager_firms(id);
ALTER TABLE owner_mandates ADD COLUMN firm_id uuid REFERENCES manager_firms(id);

-- Firm KYB through verification-service (BUSINESS, subject = firm).
ALTER TABLE verification_refs ADD COLUMN firm_id uuid REFERENCES manager_firms(id);
ALTER TABLE verification_refs DROP CONSTRAINT verification_refs_verification_type_check;
ALTER TABLE verification_refs ADD CONSTRAINT verification_refs_verification_type_check
    CHECK (verification_type IN ('IDENTITY','PROFESSIONAL_CREDENTIAL','INSURANCE_COVER','BUSINESS'));
ALTER TABLE verification_refs ADD CONSTRAINT verification_refs_business_firm_check
    CHECK ((verification_type = 'BUSINESS') = (firm_id IS NOT NULL));
CREATE UNIQUE INDEX verification_refs_firm_open_uniq ON verification_refs (firm_id, verification_type)
    WHERE firm_id IS NOT NULL AND status IN ('DRAFT','SUBMITTED','PROCESSING','MANUAL_REVIEW');

-- +goose Down
DROP INDEX verification_refs_firm_open_uniq;
ALTER TABLE verification_refs DROP CONSTRAINT verification_refs_business_firm_check;
ALTER TABLE verification_refs DROP CONSTRAINT verification_refs_verification_type_check;
ALTER TABLE verification_refs ADD CONSTRAINT verification_refs_verification_type_check
    CHECK (verification_type IN ('IDENTITY','PROFESSIONAL_CREDENTIAL','INSURANCE_COVER'));
ALTER TABLE verification_refs DROP COLUMN firm_id;
ALTER TABLE owner_mandates DROP COLUMN firm_id;
ALTER TABLE mandates DROP COLUMN firm_id;
DROP TABLE capacity_reservations;
DROP TABLE capacity_rules;
DROP TRIGGER staff_assignment_history_no_update ON staff_assignment_history;
DROP FUNCTION staff_assignment_history_append_only();
DROP TABLE staff_assignment_history;
DROP TABLE staff_shifts;
DROP TABLE staff_scope_grants;
DROP TABLE staff_invitations;
DROP TABLE staff_memberships;
DROP TABLE firm_roles;
DROP TABLE firm_teams;
DROP TABLE firm_branches;
DROP TABLE manager_firms;
