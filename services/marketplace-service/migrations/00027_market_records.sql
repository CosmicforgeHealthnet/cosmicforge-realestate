-- +goose Up
-- What a customer has open with owners and companies: viewings, applications,
-- offers, leases, purchases, stays and what follows from them. The origin
-- decides every state; this is a copy that lists, calendars and alerts read.
CREATE TABLE market_records (
    id                 uuid PRIMARY KEY,
    account_id         uuid NOT NULL REFERENCES domain_accounts(id),
    source             text NOT NULL CHECK (source IN ('OWNER','COMPANY')),
    kind               text NOT NULL,
    source_id          uuid NOT NULL,
    family             text NOT NULL,
    parent_kind        text NOT NULL DEFAULT '',
    parent_id          uuid,
    listing_id         uuid,
    origin_property_id uuid,
    unit_id            uuid,
    organisation_id    uuid,
    state              text NOT NULL,
    title              text NOT NULL DEFAULT '',
    starts_at          timestamptz,
    ends_at            timestamptz,
    respond_by         timestamptz,
    amount_minor       bigint,
    currency           text NOT NULL DEFAULT '',
    next_actions       text[] NOT NULL DEFAULT '{}',
    version            bigint NOT NULL,
    created_at         timestamptz NOT NULL,
    changed_at         timestamptz NOT NULL,
    synced_at          timestamptz NOT NULL DEFAULT now(),
    ended_access_at    timestamptz,
    UNIQUE (account_id, source, kind, source_id),
    CHECK ((source='COMPANY') = (organisation_id IS NOT NULL))
);
CREATE INDEX market_records_list ON market_records (account_id, changed_at DESC, id DESC) WHERE ended_access_at IS NULL;
CREATE INDEX market_records_listing ON market_records (account_id, listing_id);
CREATE INDEX market_records_parent ON market_records (account_id, source, parent_id);
CREATE INDEX market_records_dates ON market_records (account_id, starts_at) WHERE ended_access_at IS NULL;

-- Every state the customer was shown. It stays when the record ends.
CREATE TABLE market_record_steps (
    id         uuid PRIMARY KEY,
    record_id  uuid NOT NULL REFERENCES market_records(id) ON DELETE CASCADE,
    state      text NOT NULL,
    version    bigint NOT NULL,
    at         timestamptz NOT NULL,
    UNIQUE (record_id, version, state)
);

-- When an account's records were last read at the origin, and whether an
-- event said that they changed.
CREATE TABLE market_record_sync (
    account_id   uuid PRIMARY KEY REFERENCES domain_accounts(id) ON DELETE CASCADE,
    synced_at    timestamptz NOT NULL DEFAULT 'epoch',
    due_at       timestamptz,
    attempts     integer NOT NULL DEFAULT 0,
    last_error   text NOT NULL DEFAULT ''
);
CREATE INDEX market_record_sync_due ON market_record_sync (due_at) WHERE due_at IS NOT NULL;

-- A rental application as the customer writes it. It reaches the owner or
-- the company only when the customer submits it.
CREATE TABLE market_applications (
    id             uuid PRIMARY KEY,
    account_id     uuid NOT NULL REFERENCES domain_accounts(id),
    property_id    uuid NOT NULL REFERENCES market_properties(id),
    state          text NOT NULL DEFAULT 'DRAFT' CHECK (state IN ('DRAFT','SUBMITTED','DISCARDED')),
    content        jsonb NOT NULL,
    record_id      uuid REFERENCES market_records(id),
    offer_version  bigint,
    submitted_at   timestamptz,
    version        bigint NOT NULL DEFAULT 1,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    CHECK ((state='SUBMITTED') = (submitted_at IS NOT NULL))
);
CREATE UNIQUE INDEX market_applications_one_draft ON market_applications (account_id, property_id) WHERE state='DRAFT';
CREATE INDEX market_applications_list ON market_applications (account_id, id DESC);

-- What the customer did with a record, for their own timeline. It keeps no
-- text and no document, only what was done and when.
CREATE TABLE market_record_actions (
    id         uuid PRIMARY KEY,
    record_id  uuid NOT NULL REFERENCES market_records(id) ON DELETE CASCADE,
    account_id uuid NOT NULL,
    action     text NOT NULL,
    at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX market_record_actions_record ON market_record_actions (record_id, id);

-- People who do something together: a household, a family, a company, joint
-- buyers or travel companions. Nobody joins without accepting, and being in
-- a circle shows only what is shared with it.
CREATE TABLE market_circles (
    id          uuid PRIMARY KEY,
    kind        text NOT NULL CHECK (kind IN ('HOUSEHOLD','FAMILY','COMPANY','JOINT_BUYERS','TRAVEL')),
    name        text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    company_ref text NOT NULL DEFAULT '',
    created_by  uuid NOT NULL REFERENCES domain_accounts(id),
    closed_at   timestamptz,
    version     bigint NOT NULL DEFAULT 1,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE market_circle_members (
    id           uuid PRIMARY KEY,
    circle_id    uuid NOT NULL REFERENCES market_circles(id),
    account_id   uuid REFERENCES domain_accounts(id),
    invited_name text NOT NULL CHECK (length(invited_name) BETWEEN 1 AND 200),
    role         text NOT NULL CHECK (role IN ('ORGANISER','CO_APPLICANT','CO_TENANT','ROOMMATE','OCCUPANT','GUARANTOR','JOINT_BUYER','REPRESENTATIVE','COMPANION','ADVISER')),
    permissions  text[] NOT NULL CHECK (permissions <@ '{VIEW,ACT,SIGN,DOCUMENTS,EXPENSES,MANAGE}'::text[]),
    state        text NOT NULL CHECK (state IN ('INVITED','ACTIVE','DECLINED','EXPIRED','LEFT','REMOVED')),
    token_hash   text UNIQUE,
    expires_at   timestamptz,
    invited_by   uuid NOT NULL REFERENCES domain_accounts(id),
    joined_at    timestamptz,
    ended_at     timestamptz,
    ended_reason text NOT NULL DEFAULT '',
    version      bigint NOT NULL DEFAULT 1,
    created_at   timestamptz NOT NULL DEFAULT now(),
    CHECK (state<>'INVITED' OR token_hash IS NOT NULL AND expires_at IS NOT NULL),
    CHECK (state NOT IN ('ACTIVE','LEFT') OR account_id IS NOT NULL AND joined_at IS NOT NULL),
    CHECK ((state IN ('LEFT','REMOVED')) = (ended_at IS NOT NULL))
);
CREATE UNIQUE INDEX market_circle_members_one_active ON market_circle_members (circle_id, account_id) WHERE state='ACTIVE';
CREATE INDEX market_circle_members_account ON market_circle_members (account_id, state);

-- A record that its customer lets the circle see.
CREATE TABLE market_circle_records (
    circle_id  uuid NOT NULL REFERENCES market_circles(id),
    record_id  uuid NOT NULL REFERENCES market_records(id) ON DELETE CASCADE,
    shared_by  uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (circle_id, record_id)
);
CREATE INDEX market_circle_records_record ON market_circle_records (record_id);

CREATE TABLE market_circle_messages (
    id         uuid PRIMARY KEY,
    circle_id  uuid NOT NULL REFERENCES market_circles(id),
    author_id  uuid NOT NULL,
    author     text NOT NULL,
    kind       text NOT NULL CHECK (kind IN ('MESSAGE','NOTICE')),
    body       text NOT NULL CHECK (length(body) BETWEEN 1 AND 2000),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX market_circle_messages_list ON market_circle_messages (circle_id, id DESC);

-- A cost the circle shares. The lease or the seller still asks the persons
-- who signed; this says who bears what between them.
CREATE TABLE market_expenses (
    id           uuid PRIMARY KEY,
    circle_id    uuid NOT NULL REFERENCES market_circles(id),
    record_id    uuid REFERENCES market_records(id) ON DELETE SET NULL,
    kind         text NOT NULL CHECK (kind IN ('RENT','DEPOSIT','SERVICE_CHARGE','UTILITY','OTHER')),
    title        text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
    amount_minor bigint NOT NULL CHECK (amount_minor>0),
    currency     text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    due_on       date,
    rule         text NOT NULL CHECK (rule IN ('EQUAL','SHARES','AMOUNTS')),
    corrects_id  uuid REFERENCES market_expenses(id),
    created_by   uuid NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX market_expenses_one_correction ON market_expenses (corrects_id) WHERE corrects_id IS NOT NULL;
CREATE INDEX market_expenses_circle ON market_expenses (circle_id, id DESC);
CREATE TABLE market_expense_shares (
    expense_id   uuid NOT NULL REFERENCES market_expenses(id),
    member_id    uuid NOT NULL REFERENCES market_circle_members(id),
    amount_minor bigint NOT NULL CHECK (amount_minor>=0),
    settled_minor bigint NOT NULL DEFAULT 0 CHECK (settled_minor BETWEEN 0 AND amount_minor),
    PRIMARY KEY (expense_id, member_id)
);
-- What a member says they paid and the person who received it confirms. It
-- is a note between them and never a platform receipt.
CREATE TABLE market_expense_payments (
    id           uuid PRIMARY KEY,
    expense_id   uuid NOT NULL,
    member_id    uuid NOT NULL,
    amount_minor bigint NOT NULL CHECK (amount_minor>0),
    media_id     uuid,
    recorded_by  uuid NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (expense_id, member_id) REFERENCES market_expense_shares(expense_id, member_id)
);
-- +goose StatementBegin
CREATE FUNCTION market_keep_expenses() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'a shared cost is corrected by a new one, never changed';
END $$;
-- +goose StatementEnd
CREATE TRIGGER market_expenses_immutable BEFORE UPDATE OF amount_minor, currency, circle_id, kind, rule OR DELETE ON market_expenses FOR EACH ROW EXECUTE FUNCTION market_keep_expenses();
CREATE TRIGGER market_expense_payments_immutable BEFORE UPDATE OR DELETE ON market_expense_payments FOR EACH ROW EXECUTE FUNCTION market_keep_expenses();

-- +goose Down
DROP TABLE market_expense_payments, market_expense_shares, market_expenses, market_circle_messages, market_circle_records, market_circle_members, market_circles;
DROP FUNCTION market_keep_expenses();
DROP TABLE market_record_actions, market_applications, market_record_sync, market_record_steps, market_records;
