-- +goose Up
-- What a customer can show about themselves. basis says what stands behind an
-- item: only VERIFIED was checked by the Verification service.
CREATE TABLE market_trust_items (
    id              uuid PRIMARY KEY,
    account_id      uuid NOT NULL REFERENCES domain_accounts(id),
    kind            text NOT NULL CHECK (kind IN ('IDENTITY','BUSINESS','EMPLOYMENT','INCOME','GUARANTOR','RENTAL_REFERENCE','LICENCE','FUNDS','OTHER')),
    title           text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
    issuer          text NOT NULL DEFAULT '',
    facts           jsonb NOT NULL DEFAULT '{}',
    media           uuid[] NOT NULL DEFAULT '{}',
    basis           text NOT NULL CHECK (basis IN ('STATED','DOCUMENT','REFEREE','VERIFIED')),
    state           text NOT NULL CHECK (state IN ('ACTIVE','UNDER_REVIEW','VERIFIED','REJECTED','EXPIRED','WAITING_FOR_REFEREE','DECLINED_BY_REFEREE','CHALLENGED','WITHDRAWN')),
    reason_code     text NOT NULL DEFAULT '',
    verification_id uuid UNIQUE,
    checked_at      timestamptz,
    decision_basis  text NOT NULL DEFAULT '',
    issued_on       date,
    expires_at      timestamptz,
    referee_token   text UNIQUE,
    referee_until   timestamptz,
    referee_name    text NOT NULL DEFAULT '',
    referee_answer  text NOT NULL DEFAULT '',
    version         bigint NOT NULL DEFAULT 1,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CHECK ((basis='VERIFIED') = (state='VERIFIED' OR verification_id IS NOT NULL AND state IN ('EXPIRED','CHALLENGED','WITHDRAWN') AND decision_basis<>''))
);
CREATE INDEX market_trust_items_account ON market_trust_items (account_id, id DESC) WHERE state<>'WITHDRAWN';
CREATE INDEX market_trust_items_review ON market_trust_items (updated_at) WHERE state='UNDER_REVIEW';

CREATE TABLE market_trust_shares (
    id          uuid PRIMARY KEY,
    account_id  uuid NOT NULL REFERENCES domain_accounts(id),
    recipient   text NOT NULL CHECK (length(recipient) BETWEEN 2 AND 200),
    purpose     text NOT NULL CHECK (purpose IN ('RENTAL_APPLICATION','PURCHASE','COMMERCIAL_LEASE','STAY','FINANCING','INSURANCE','PROFESSIONAL_SERVICE','OTHER')),
    items       uuid[] NOT NULL CHECK (cardinality(items) BETWEEN 0 AND 30),
    history     text[] NOT NULL DEFAULT '{}' CHECK (history <@ '{LEASES,STAYS,PURCHASES,PAYMENTS}'::text[]),
    documents   boolean NOT NULL DEFAULT false,
    token_hash  text NOT NULL UNIQUE,
    expires_at  timestamptz NOT NULL,
    revoked_at  timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    CHECK (cardinality(items)>0 OR cardinality(history)>0)
);
CREATE INDEX market_trust_shares_account ON market_trust_shares (account_id, id DESC);

-- Every look at a shared item or document, for its owner to read.
CREATE TABLE market_trust_reads (
    id         uuid PRIMARY KEY,
    share_id   uuid NOT NULL REFERENCES market_trust_shares(id),
    action     text NOT NULL CHECK (action IN ('OPENED','DOCUMENT_LINK','REFUSED')),
    item_id    uuid,
    reader     text NOT NULL,
    at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX market_trust_reads_share ON market_trust_reads (share_id, id DESC);

-- What a person agreed to, for whom and for how long. Withdrawing adds the
-- end; the row stays as evidence.
CREATE TABLE market_consents (
    id           uuid PRIMARY KEY,
    account_id   uuid NOT NULL REFERENCES domain_accounts(id),
    purpose      text NOT NULL,
    audience     text NOT NULL,
    subject_kind text NOT NULL DEFAULT '',
    subject_id   uuid,
    data         text[] NOT NULL,
    notice       text NOT NULL,
    given_at     timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz,
    withdrawn_at timestamptz
);
CREATE INDEX market_consents_account ON market_consents (account_id, id DESC);

-- One case for every matter that a person of the platform must decide:
-- safety, fraud, disputes, bills, screening, privacy and account standing.
CREATE TABLE market_cases (
    id            uuid PRIMARY KEY,
    reference     text NOT NULL UNIQUE,
    account_id    uuid NOT NULL REFERENCES domain_accounts(id),
    area          text NOT NULL CHECK (area IN ('SAFETY','FRAUD','DISPUTE','UTILITY','TRUST','PRIVACY','ACCOUNT')),
    category      text NOT NULL,
    priority      text NOT NULL CHECK (priority IN ('URGENT','HIGH','NORMAL')),
    state         text NOT NULL DEFAULT 'OPEN' CHECK (state IN ('OPEN','IN_REVIEW','INFORMATION_NEEDED','DECIDED','APPEALED','CLOSED','WITHDRAWN')),
    subject_kind  text NOT NULL DEFAULT '',
    subject_id    uuid,
    record_id     uuid REFERENCES market_records(id),
    property_id   uuid REFERENCES market_properties(id),
    origin_case   uuid,
    statement     text NOT NULL CHECK (length(statement) BETWEEN 1 AND 4000),
    outcome       text CHECK (outcome IN ('UPHELD','PARTLY_UPHELD','NOT_UPHELD','COMPLETED','REFUSED')),
    decision      text NOT NULL DEFAULT '',
    decided_by    uuid,
    decided_at    timestamptz,
    appeal_until  timestamptz,
    appealed_at   timestamptz,
    assignee_id   uuid,
    respond_by    timestamptz NOT NULL,
    answered_at   timestamptz,
    version       bigint NOT NULL DEFAULT 1,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CHECK ((state='DECIDED') <= (outcome IS NOT NULL AND decided_at IS NOT NULL AND decision<>''))
);
CREATE INDEX market_cases_account ON market_cases (account_id, id DESC);
CREATE INDEX market_cases_queue ON market_cases (respond_by) WHERE state IN ('OPEN','IN_REVIEW','APPEALED');
CREATE UNIQUE INDEX market_cases_one_open ON market_cases (account_id, area, category, coalesce(subject_id,record_id,property_id,account_id)) WHERE state IN ('OPEN','IN_REVIEW','INFORMATION_NEEDED','APPEALED');

CREATE TABLE market_case_entries (
    id         uuid PRIMARY KEY,
    case_id    uuid NOT NULL REFERENCES market_cases(id),
    author     text NOT NULL CHECK (author IN ('CUSTOMER','STAFF','SYSTEM')),
    author_id  uuid,
    kind       text NOT NULL CHECK (kind IN ('REPORT','EVIDENCE','NOTE','QUESTION','ANSWER','ASSIGNED','DECISION','APPEAL','WITHDRAWN','ACTION')),
    body       text NOT NULL DEFAULT '' CHECK (length(body)<=4000),
    media      uuid[] NOT NULL DEFAULT '{}',
    internal   boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX market_case_entries_case ON market_case_entries (case_id, id);
-- +goose StatementBegin
CREATE FUNCTION market_keep_entries() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'the history of a case is never changed';
END $$;
-- +goose StatementEnd
CREATE TRIGGER market_case_entries_immutable BEFORE UPDATE OR DELETE ON market_case_entries FOR EACH ROW EXECUTE FUNCTION market_keep_entries();
CREATE TRIGGER market_trust_reads_immutable BEFORE UPDATE OR DELETE ON market_trust_reads FOR EACH ROW EXECUTE FUNCTION market_keep_entries();

-- Meters and bills of the places somebody lives or works in.
CREATE TABLE market_utilities (
    id           uuid PRIMARY KEY,
    account_id   uuid NOT NULL REFERENCES domain_accounts(id),
    record_id    uuid NOT NULL REFERENCES market_records(id),
    kind         text NOT NULL CHECK (kind IN ('ELECTRICITY','WATER','GAS','GENERATOR','INTERNET','WASTE','SECURITY','SERVICE_CHARGE','OTHER')),
    supplier     text NOT NULL CHECK (length(supplier) BETWEEN 1 AND 200),
    number_tail  text NOT NULL DEFAULT '' CHECK (length(number_tail)<=4),
    billing      text NOT NULL CHECK (billing IN ('PREPAID','POSTPAID','INCLUDED_IN_RENT','SHARED')),
    pays         text NOT NULL CHECK (pays IN ('ME','OWNER','SHARED')),
    share_bps    integer NOT NULL DEFAULT 10000 CHECK (share_bps BETWEEN 0 AND 10000),
    closed_at    timestamptz,
    version      bigint NOT NULL DEFAULT 1,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX market_utilities_account ON market_utilities (account_id, id DESC);
CREATE TABLE market_utility_readings (
    id          uuid PRIMARY KEY,
    utility_id  uuid NOT NULL REFERENCES market_utilities(id),
    purpose     text NOT NULL CHECK (purpose IN ('MOVE_IN','PERIODIC','MOVE_OUT')),
    value       numeric(18,3) NOT NULL CHECK (value>=0),
    unit        text NOT NULL CHECK (length(unit) BETWEEN 1 AND 20),
    media_id    uuid,
    read_on     date NOT NULL,
    corrects_id uuid REFERENCES market_utility_readings(id),
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX market_utility_readings_list ON market_utility_readings (utility_id, read_on DESC, id DESC);
CREATE TABLE market_utility_bills (
    id            uuid PRIMARY KEY,
    utility_id    uuid NOT NULL REFERENCES market_utilities(id),
    kind          text NOT NULL CHECK (kind IN ('BILL','INTERRUPTION')),
    reference     text NOT NULL DEFAULT '',
    period_from   date NOT NULL,
    period_to     date NOT NULL,
    total_minor   bigint NOT NULL DEFAULT 0 CHECK (total_minor>=0),
    mine_minor    bigint NOT NULL DEFAULT 0 CHECK (mine_minor BETWEEN 0 AND total_minor),
    currency      text NOT NULL DEFAULT 'NGN',
    estimated     boolean NOT NULL DEFAULT false,
    due_on        date,
    paid_minor    bigint NOT NULL DEFAULT 0 CHECK (paid_minor BETWEEN 0 AND mine_minor),
    state         text NOT NULL CHECK (state IN ('OPEN','PAID_OUTSIDE','DISPUTED','CORRECTED','NOTICE')),
    media_id      uuid,
    receipt_id    uuid,
    case_id       uuid REFERENCES market_cases(id),
    note          text NOT NULL DEFAULT '',
    version       bigint NOT NULL DEFAULT 1,
    created_at    timestamptz NOT NULL DEFAULT now(),
    CHECK (period_to>=period_from)
);
CREATE INDEX market_utility_bills_list ON market_utility_bills (utility_id, period_to DESC, id DESC);
CREATE UNIQUE INDEX market_utility_bills_once ON market_utility_bills (utility_id, reference) WHERE reference<>'' AND kind='BILL';

-- Closing an account takes time so that it can be taken back.
ALTER TABLE domain_accounts DROP CONSTRAINT domain_accounts_status_check;
ALTER TABLE domain_accounts ADD CONSTRAINT domain_accounts_status_check CHECK (status IN ('ACTIVE','SUSPENDED','CLOSED'));
CREATE TABLE market_closures (
    id           uuid PRIMARY KEY,
    account_id   uuid NOT NULL REFERENCES domain_accounts(id),
    state        text NOT NULL CHECK (state IN ('BLOCKED','WAITING','CANCELLED','CLOSED')),
    reason       text NOT NULL DEFAULT '' CHECK (length(reason)<=1000),
    checklist    jsonb NOT NULL,
    closes_at    timestamptz,
    closed_at    timestamptz,
    version      bigint NOT NULL DEFAULT 1,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CHECK ((state='WAITING') <= (closes_at IS NOT NULL)),
    CHECK ((state='CLOSED') = (closed_at IS NOT NULL))
);
CREATE UNIQUE INDEX market_closures_one_open ON market_closures (account_id) WHERE state IN ('BLOCKED','WAITING');
CREATE INDEX market_closures_due ON market_closures (closes_at) WHERE state='WAITING';

-- +goose Down
DROP TABLE market_closures, market_utility_bills, market_utility_readings, market_utilities, market_case_entries, market_cases, market_consents, market_trust_reads, market_trust_shares, market_trust_items;
DROP FUNCTION market_keep_entries();
ALTER TABLE domain_accounts DROP CONSTRAINT domain_accounts_status_check;
ALTER TABLE domain_accounts ADD CONSTRAINT domain_accounts_status_check CHECK (status IN ('ACTIVE','SUSPENDED'));
