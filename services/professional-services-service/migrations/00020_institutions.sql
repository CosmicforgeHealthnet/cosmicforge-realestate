-- +goose Up
-- Institutions that commission work by the portfolio. An institution is a
-- verified firm workspace. Nothing here is a banking or insurance licence,
-- and nothing here decides about credit or cover.
CREATE TABLE institutions (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL UNIQUE REFERENCES workspaces(id), kind text NOT NULL CHECK (kind IN ('LENDER','INSURER','INVESTOR','PROPERTY_FIRM','DEVELOPER','GOVERNMENT','CONSTRUCTION')), purpose text NOT NULL, applied_by uuid NOT NULL REFERENCES domain_accounts(id),
    max_rows int NOT NULL DEFAULT 1000 CHECK (max_rows BETWEEN 1 AND 1000), max_open int NOT NULL DEFAULT 5000 CHECK (max_open BETWEEN 1 AND 100000), decided_by text NOT NULL DEFAULT '', decided_at timestamptz, reason text NOT NULL DEFAULT '',
    state text NOT NULL CHECK (state IN ('APPLIED','APPROVED','REJECTED','SUSPENDED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE TRIGGER institutions_guard BEFORE UPDATE OR DELETE ON institutions FOR EACH ROW EXECUTE FUNCTION domain_state_guard('APPLIED>APPROVED,APPLIED>REJECTED,REJECTED>APPLIED,APPROVED>SUSPENDED,SUSPENDED>APPROVED');

CREATE TABLE portfolios (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), unit_id uuid REFERENCES firm_units(id), name text NOT NULL, currency text NOT NULL, budget_minor bigint NOT NULL CHECK (budget_minor>0), committed_minor bigint NOT NULL DEFAULT 0 CHECK (committed_minor>=0), sla_days int NOT NULL CHECK (sla_days BETWEEN 1 AND 365), created_by uuid NOT NULL REFERENCES domain_accounts(id),
    state text NOT NULL CHECK (state IN ('ACTIVE','CLOSED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (workspace_id,name), CHECK (committed_minor<=budget_minor));
CREATE TRIGGER portfolios_guard BEFORE UPDATE OR DELETE ON portfolios FOR EACH ROW EXECUTE FUNCTION domain_state_guard('ACTIVE>CLOSED');
CREATE TABLE portfolio_access (portfolio_id uuid NOT NULL REFERENCES portfolios(id), account_id uuid NOT NULL REFERENCES domain_accounts(id), role text NOT NULL CHECK (role IN ('VIEWER','REQUESTER','APPROVER')), granted_by uuid NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (portfolio_id,account_id));
CREATE INDEX portfolio_access_account ON portfolio_access (account_id);

CREATE TABLE standing_agreements (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), provider_id uuid NOT NULL REFERENCES workspaces(id), title text NOT NULL, currency text NOT NULL, prices jsonb NOT NULL, reliance text NOT NULL, terms text NOT NULL, max_open int NOT NULL CHECK (max_open BETWEEN 1 AND 100000), starts_on date NOT NULL, ends_on date NOT NULL, digest text NOT NULL,
    proposed_by uuid NOT NULL REFERENCES domain_accounts(id), signed_by uuid REFERENCES domain_accounts(id), signed_at timestamptz, reason text NOT NULL DEFAULT '', state text NOT NULL CHECK (state IN ('PROPOSED','ACTIVE','DECLINED','ENDED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), CHECK (workspace_id<>provider_id), CHECK (ends_on>=starts_on), CHECK (state<>'ACTIVE' OR signed_by IS NOT NULL));
CREATE INDEX standing_agreements_workspace ON standing_agreements (workspace_id,state);
CREATE INDEX standing_agreements_provider ON standing_agreements (provider_id,id DESC);
CREATE TRIGGER standing_agreements_guard BEFORE UPDATE OR DELETE ON standing_agreements FOR EACH ROW EXECUTE FUNCTION domain_state_guard('PROPOSED>ACTIVE,PROPOSED>DECLINED,ACTIVE>ENDED,PROPOSED>ENDED');

CREATE TABLE institution_clients (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), name text NOT NULL, portfolio_ids uuid[] NOT NULL CHECK (cardinality(portfolio_ids) BETWEEN 1 AND 100), scopes text[] NOT NULL CHECK (cardinality(scopes)>0), secret_hash text NOT NULL, previous_hash text, previous_until timestamptz, per_minute int NOT NULL CHECK (per_minute BETWEEN 1 AND 6000), per_day int NOT NULL CHECK (per_day BETWEEN 1 AND 10000000),
    expires_at timestamptz NOT NULL, created_by uuid NOT NULL REFERENCES domain_accounts(id), last_used_at timestamptz, reason text NOT NULL DEFAULT '', state text NOT NULL CHECK (state IN ('ACTIVE','REVOKED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX institution_clients_workspace ON institution_clients (workspace_id,id DESC);
CREATE TRIGGER institution_clients_guard BEFORE UPDATE OR DELETE ON institution_clients FOR EACH ROW EXECUTE FUNCTION domain_state_guard('ACTIVE>REVOKED');
CREATE TABLE client_usage (client_id uuid NOT NULL REFERENCES institution_clients(id), minute timestamptz NOT NULL, calls int NOT NULL DEFAULT 1, PRIMARY KEY (client_id,minute));

CREATE TABLE batches (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), portfolio_id uuid NOT NULL REFERENCES portfolios(id), batch_key text NOT NULL, name text NOT NULL, digest text NOT NULL, rows_total int NOT NULL, rows_valid int NOT NULL, rows_invalid int NOT NULL, held boolean NOT NULL DEFAULT false, estimate_minor bigint NOT NULL DEFAULT 0, accept_partial boolean NOT NULL DEFAULT false,
    created_by uuid REFERENCES domain_accounts(id), client_id uuid REFERENCES institution_clients(id), approved_by uuid REFERENCES domain_accounts(id), approved_at timestamptz, finished_at timestamptz, reason text NOT NULL DEFAULT '', state text NOT NULL CHECK (state IN ('DRAFT','RUNNING','FINISHED','CANCELLED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (portfolio_id,batch_key), CHECK ((created_by IS NULL)<>(client_id IS NULL)));
CREATE INDEX batches_running ON batches (updated_at) WHERE state='RUNNING';
CREATE INDEX batches_portfolio ON batches (portfolio_id,id DESC);
CREATE TRIGGER batches_guard BEFORE UPDATE OR DELETE ON batches FOR EACH ROW EXECUTE FUNCTION domain_state_guard('DRAFT>RUNNING,DRAFT>CANCELLED,RUNNING>FINISHED,RUNNING>CANCELLED,FINISHED>RUNNING');
CREATE TABLE batch_rows (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), portfolio_id uuid NOT NULL REFERENCES portfolios(id), batch_id uuid NOT NULL REFERENCES batches(id), line int NOT NULL, row_key text NOT NULL, external_ref text NOT NULL DEFAULT '', service text NOT NULL DEFAULT '', region text NOT NULL DEFAULT '', data jsonb NOT NULL, errors jsonb NOT NULL DEFAULT '[]', deadline date, due_on date,
    agreement_id uuid REFERENCES standing_agreements(id), provider_id uuid REFERENCES workspaces(id), lead_id uuid REFERENCES domain_accounts(id), mandate_id uuid UNIQUE REFERENCES mandates(id), price_minor bigint NOT NULL DEFAULT 0, refused uuid[] NOT NULL DEFAULT '{}', assigned_by text NOT NULL DEFAULT '', attempts int NOT NULL DEFAULT 0, next_attempt_at timestamptz NOT NULL DEFAULT now(), reason text NOT NULL DEFAULT '', report_id uuid REFERENCES reports(id), done_at timestamptz,
    state text NOT NULL CHECK (state IN ('VALID','INVALID','QUEUED','UNALLOCATED','ASSIGNED','ACCEPTED','DELIVERED','COMPLETED','ENDED','CANCELLED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (batch_id,line), CHECK (state NOT IN ('ASSIGNED','ACCEPTED','DELIVERED','COMPLETED') OR mandate_id IS NOT NULL));
CREATE UNIQUE INDEX batch_rows_key ON batch_rows (portfolio_id,row_key) WHERE state NOT IN ('INVALID','CANCELLED');
CREATE INDEX batch_rows_queue ON batch_rows (batch_id,line) WHERE state='QUEUED';
CREATE INDEX batch_rows_live ON batch_rows (id) WHERE state IN ('ASSIGNED','ACCEPTED','DELIVERED');
CREATE INDEX batch_rows_list ON batch_rows (portfolio_id,id DESC);
CREATE INDEX batch_rows_agreement ON batch_rows (agreement_id) WHERE state IN ('ASSIGNED','ACCEPTED');
CREATE TRIGGER batch_rows_guard BEFORE UPDATE OR DELETE ON batch_rows FOR EACH ROW EXECUTE FUNCTION domain_state_guard('VALID>QUEUED,VALID>CANCELLED,QUEUED>ASSIGNED,QUEUED>UNALLOCATED,QUEUED>CANCELLED,UNALLOCATED>QUEUED,UNALLOCATED>ASSIGNED,UNALLOCATED>CANCELLED,ASSIGNED>ACCEPTED,ASSIGNED>QUEUED,ACCEPTED>DELIVERED,ACCEPTED>COMPLETED,ACCEPTED>ENDED,DELIVERED>COMPLETED,DELIVERED>ENDED,ENDED>QUEUED,ENDED>CANCELLED');

CREATE TABLE portfolio_statements (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), portfolio_id uuid NOT NULL REFERENCES portfolios(id), number text NOT NULL, currency text NOT NULL, lines jsonb NOT NULL, total_minor bigint NOT NULL, digest text NOT NULL, created_by uuid NOT NULL REFERENCES domain_accounts(id), approved_by uuid, approved_at timestamptz,
    state text NOT NULL CHECK (state IN ('OPEN','APPROVED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (workspace_id,number));
CREATE TRIGGER portfolio_statements_guard BEFORE UPDATE OR DELETE ON portfolio_statements FOR EACH ROW EXECUTE FUNCTION domain_state_guard('OPEN>APPROVED');
CREATE TABLE portfolio_exports (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), portfolio_id uuid NOT NULL REFERENCES portfolios(id), content text NOT NULL, statement text NOT NULL, algorithm text NOT NULL, key_id text NOT NULL REFERENCES signing_keys(id), signature text NOT NULL, rows int NOT NULL, created_by uuid NOT NULL REFERENCES domain_accounts(id), expires_at timestamptz NOT NULL, reason text NOT NULL DEFAULT '',
    state text NOT NULL CHECK (state IN ('READY','REVOKED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX portfolio_exports_list ON portfolio_exports (portfolio_id,id DESC);
CREATE TRIGGER portfolio_exports_guard BEFORE UPDATE OR DELETE ON portfolio_exports FOR EACH ROW EXECUTE FUNCTION domain_state_guard('READY>REVOKED');

CREATE TABLE webhooks (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), url text NOT NULL, portfolio_ids uuid[] NOT NULL CHECK (cardinality(portfolio_ids) BETWEEN 1 AND 100), kinds text[] NOT NULL CHECK (cardinality(kinds)>0), secret_revision int NOT NULL DEFAULT 1, previous_until timestamptz, verified_at timestamptz, created_by uuid NOT NULL REFERENCES domain_accounts(id), reason text NOT NULL DEFAULT '',
    state text NOT NULL CHECK (state IN ('UNVERIFIED','ACTIVE','REVOKED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX webhooks_workspace ON webhooks (workspace_id,id DESC);
CREATE TRIGGER webhooks_guard BEFORE UPDATE OR DELETE ON webhooks FOR EACH ROW EXECUTE FUNCTION domain_state_guard('UNVERIFIED>ACTIVE,UNVERIFIED>REVOKED,ACTIVE>REVOKED');
CREATE TABLE webhook_deliveries (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), webhook_id uuid NOT NULL REFERENCES webhooks(id), event_id uuid NOT NULL, kind text NOT NULL, payload text NOT NULL, attempts int NOT NULL DEFAULT 0, next_attempt_at timestamptz NOT NULL, last_status int NOT NULL DEFAULT 0, last_error text NOT NULL DEFAULT '', delivered_at timestamptz, replay_of uuid REFERENCES webhook_deliveries(id),
    state text NOT NULL CHECK (state IN ('PENDING','DELIVERED','DEAD','CANCELLED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX webhook_deliveries_due ON webhook_deliveries (next_attempt_at) WHERE state='PENDING';
CREATE INDEX webhook_deliveries_list ON webhook_deliveries (webhook_id,id DESC);
CREATE TRIGGER webhook_deliveries_guard BEFORE UPDATE OR DELETE ON webhook_deliveries FOR EACH ROW EXECUTE FUNCTION domain_state_guard('PENDING>DELIVERED,PENDING>DEAD,PENDING>CANCELLED');

-- +goose Down
-- +goose StatementBegin
DO $guard$ BEGIN
    IF EXISTS (SELECT FROM institutions) THEN RAISE EXCEPTION 'institutional records exist; use verified recovery'; END IF;
END $guard$;
-- +goose StatementEnd
DROP TABLE webhook_deliveries,webhooks,portfolio_exports,portfolio_statements,batch_rows,batches,client_usage,institution_clients,standing_agreements,portfolio_access,portfolios,institutions;
