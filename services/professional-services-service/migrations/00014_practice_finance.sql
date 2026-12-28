-- +goose Up
-- Running a practice: tasks, time, expenses, leave, rates, invoices, charges
-- and what Payment confirmed about them. No balance or ledger is kept here.
CREATE TABLE tasks (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), mandate_id uuid REFERENCES mandates(id), title text NOT NULL, detail text NOT NULL DEFAULT '', assignee_id uuid REFERENCES domain_accounts(id), due_on date, priority text NOT NULL CHECK (priority IN ('LOW','NORMAL','HIGH')), created_by uuid NOT NULL, completed_at timestamptz, client_ref uuid,
    state text NOT NULL CHECK (state IN ('OPEN','IN_PROGRESS','DONE','CANCELLED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (workspace_id,client_ref));
CREATE INDEX tasks_open ON tasks (workspace_id,state,id DESC);
CREATE TRIGGER tasks_guard BEFORE UPDATE OR DELETE ON tasks FOR EACH ROW EXECUTE FUNCTION domain_state_guard('OPEN>IN_PROGRESS,OPEN>DONE,OPEN>CANCELLED,IN_PROGRESS>OPEN,IN_PROGRESS>DONE,IN_PROGRESS>CANCELLED,DONE>OPEN');
CREATE TABLE rates (
    id uuid PRIMARY KEY, workspace_id uuid NOT NULL REFERENCES workspaces(id), account_id uuid REFERENCES domain_accounts(id), service text NOT NULL DEFAULT '', rate_minor bigint NOT NULL CHECK (rate_minor>=0), currency text NOT NULL, effective_on date NOT NULL, created_by uuid NOT NULL, created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX rates_lookup ON rates (workspace_id,currency,effective_on DESC);
CREATE TRIGGER rates_fixed BEFORE UPDATE OR DELETE ON rates FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
CREATE TABLE work_entries (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), account_id uuid NOT NULL REFERENCES domain_accounts(id), mandate_id uuid REFERENCES mandates(id), task_id uuid REFERENCES tasks(id), kind text NOT NULL CHECK (kind IN ('TIME','EXPENSE')), done_on date NOT NULL, description text NOT NULL, category text NOT NULL, minutes int NOT NULL DEFAULT 0 CHECK (minutes BETWEEN 0 AND 1440), billable boolean NOT NULL, rate_minor bigint NOT NULL DEFAULT 0, amount_minor bigint NOT NULL CHECK (amount_minor>=0), currency text NOT NULL, media_id uuid, sha256 text NOT NULL DEFAULT '', corrects_id uuid REFERENCES work_entries(id), invoice_id uuid, decided_by uuid, decided_at timestamptz, reason text NOT NULL DEFAULT '', client_ref uuid,
    state text NOT NULL CHECK (state IN ('DRAFT','SUBMITTED','APPROVED','REJECTED','LOCKED','CORRECTED','DELETED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), CHECK ((kind='TIME')=(minutes>0)), CHECK (kind='TIME' OR amount_minor>0), CHECK (mandate_id IS NOT NULL OR NOT billable), CHECK ((state='LOCKED')=(invoice_id IS NOT NULL)), UNIQUE (workspace_id,client_ref));
CREATE INDEX work_entries_list ON work_entries (workspace_id,state,id DESC);
CREATE INDEX work_entries_mandate ON work_entries (mandate_id,state);
CREATE UNIQUE INDEX work_entries_correction ON work_entries (corrects_id) WHERE state NOT IN ('DELETED','REJECTED');
CREATE TRIGGER work_entries_guard BEFORE UPDATE OR DELETE ON work_entries FOR EACH ROW EXECUTE FUNCTION domain_state_guard('DRAFT>SUBMITTED,DRAFT>DELETED,SUBMITTED>APPROVED,SUBMITTED>REJECTED,SUBMITTED>DRAFT,REJECTED>DRAFT,REJECTED>DELETED,APPROVED>LOCKED,LOCKED>APPROVED,APPROVED>CORRECTED');
-- +goose StatementBegin
CREATE FUNCTION work_entry_fixed() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
  IF OLD.state NOT IN ('DRAFT','REJECTED') AND (NEW.account_id,NEW.mandate_id,NEW.kind,NEW.done_on,NEW.description,NEW.category,NEW.minutes,NEW.billable,NEW.rate_minor,NEW.amount_minor,NEW.currency,NEW.media_id,NEW.sha256) IS DISTINCT FROM (OLD.account_id,OLD.mandate_id,OLD.kind,OLD.done_on,OLD.description,OLD.category,OLD.minutes,OLD.billable,OLD.rate_minor,OLD.amount_minor,OLD.currency,OLD.media_id,OLD.sha256) THEN
    RAISE EXCEPTION 'submitted work entries are corrected, not edited' USING ERRCODE='23514';
  END IF;
  RETURN NEW;
END $fn$;
-- +goose StatementEnd
CREATE TRIGGER work_entries_fixed BEFORE UPDATE ON work_entries FOR EACH ROW EXECUTE FUNCTION work_entry_fixed();
CREATE TABLE leave_requests (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), account_id uuid NOT NULL REFERENCES domain_accounts(id), kind text NOT NULL CHECK (kind IN ('ANNUAL','SICK','STUDY','UNPAID','OTHER')), starts_on date NOT NULL, ends_on date NOT NULL CHECK (ends_on>=starts_on), note text NOT NULL DEFAULT '', booking_id uuid REFERENCES bookings(id), decided_by uuid, decided_at timestamptz, reason text NOT NULL DEFAULT '',
    state text NOT NULL CHECK (state IN ('REQUESTED','APPROVED','DECLINED','CANCELLED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX leave_requests_list ON leave_requests (workspace_id,state,id DESC);
CREATE TRIGGER leave_requests_guard BEFORE UPDATE OR DELETE ON leave_requests FOR EACH ROW EXECUTE FUNCTION domain_state_guard('REQUESTED>APPROVED,REQUESTED>DECLINED,REQUESTED>CANCELLED,APPROVED>CANCELLED');
CREATE TABLE account_codes (workspace_id uuid NOT NULL REFERENCES workspaces(id), category text NOT NULL, code text NOT NULL, updated_by uuid NOT NULL, updated_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (workspace_id,category));
CREATE TABLE accounting_exports (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), period_from date NOT NULL, period_to date NOT NULL CHECK (period_to>=period_from), revision int NOT NULL, content jsonb NOT NULL, digest text NOT NULL, created_by uuid NOT NULL, result text NOT NULL DEFAULT '', external_ref text NOT NULL DEFAULT '',
    state text NOT NULL CHECK (state IN ('READY','ACCEPTED','FAILED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (workspace_id,period_from,period_to,revision), UNIQUE (workspace_id,period_from,period_to,digest));
CREATE TRIGGER accounting_exports_guard BEFORE UPDATE OR DELETE ON accounting_exports FOR EACH ROW EXECUTE FUNCTION domain_state_guard('READY>ACCEPTED,READY>FAILED,FAILED>ACCEPTED');

CREATE TABLE tax_rates (
    id uuid PRIMARY KEY, workspace_id uuid NOT NULL REFERENCES workspaces(id), code text NOT NULL, label text NOT NULL, registration_number text NOT NULL, rate_bps int NOT NULL CHECK (rate_bps BETWEEN 0 AND 5000), effective_on date NOT NULL, created_by uuid NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), UNIQUE (workspace_id,code,effective_on));
CREATE TRIGGER tax_rates_fixed BEFORE UPDATE OR DELETE ON tax_rates FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
CREATE TABLE payees (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), holder_id uuid NOT NULL, currency text NOT NULL, wallet_id uuid NOT NULL, identity_id uuid NOT NULL, legal_entity text NOT NULL, verification_id uuid, payout_account_id uuid, verified_until timestamptz,
    state text NOT NULL CHECK (state IN ('REGISTERED','VERIFIED','PAYOUT_READY')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (workspace_id,currency));
CREATE TABLE identity_checks (id uuid PRIMARY KEY, account_id uuid NOT NULL REFERENCES domain_accounts(id), media_id uuid NOT NULL, reference text NOT NULL, state text NOT NULL CHECK (state IN ('UNDER_REVIEW','VERIFIED','REJECTED','EXPIRED')), expires_at timestamptz, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE UNIQUE INDEX identity_checks_open ON identity_checks (account_id) WHERE state IN ('UNDER_REVIEW','VERIFIED');
CREATE TABLE document_numbers (workspace_id uuid NOT NULL REFERENCES workspaces(id), series text NOT NULL, last int NOT NULL, PRIMARY KEY (workspace_id,series));
CREATE TABLE invoices (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), mandate_id uuid NOT NULL REFERENCES mandates(id), client_id uuid NOT NULL REFERENCES clients(id), number text, currency text NOT NULL, lines jsonb NOT NULL, instalments jsonb NOT NULL, fee_minor bigint NOT NULL CHECK (fee_minor>=0), expense_minor bigint NOT NULL CHECK (expense_minor>=0), tax_minor bigint NOT NULL DEFAULT 0 CHECK (tax_minor>=0), total_minor bigint NOT NULL CHECK (total_minor>0 AND total_minor=fee_minor+expense_minor), credited_minor bigint NOT NULL DEFAULT 0 CHECK (credited_minor BETWEEN 0 AND total_minor), notes text NOT NULL DEFAULT '', digest text NOT NULL DEFAULT '', created_by uuid NOT NULL, issued_by uuid, issued_at timestamptz, reason text NOT NULL DEFAULT '',
    state text NOT NULL CHECK (state IN ('DRAFT','ISSUED','PARTIALLY_PAID','PAID','VOID','CREDITED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (workspace_id,number), CHECK (state IN ('DRAFT','VOID') OR number IS NOT NULL AND digest<>''));
CREATE INDEX invoices_mandate ON invoices (mandate_id,id DESC);
CREATE TRIGGER invoices_guard BEFORE UPDATE OR DELETE ON invoices FOR EACH ROW EXECUTE FUNCTION domain_state_guard('DRAFT>ISSUED,DRAFT>VOID,ISSUED>VOID,ISSUED>PARTIALLY_PAID,ISSUED>PAID,ISSUED>CREDITED,PARTIALLY_PAID>PAID,PARTIALLY_PAID>ISSUED,PARTIALLY_PAID>CREDITED,PAID>PARTIALLY_PAID,PAID>ISSUED,PAID>CREDITED');
-- +goose StatementBegin
CREATE FUNCTION invoice_fixed() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
  IF OLD.state<>'DRAFT' AND (NEW.number,NEW.mandate_id,NEW.client_id,NEW.currency,NEW.lines,NEW.instalments,NEW.fee_minor,NEW.expense_minor,NEW.tax_minor,NEW.total_minor,NEW.digest,NEW.issued_at,NEW.issued_by) IS DISTINCT FROM (OLD.number,OLD.mandate_id,OLD.client_id,OLD.currency,OLD.lines,OLD.instalments,OLD.fee_minor,OLD.expense_minor,OLD.tax_minor,OLD.total_minor,OLD.digest,OLD.issued_at,OLD.issued_by) THEN
    RAISE EXCEPTION 'an issued invoice does not change' USING ERRCODE='23514';
  END IF;
  RETURN NEW;
END $fn$;
-- +goose StatementEnd
CREATE TRIGGER invoices_fixed BEFORE UPDATE ON invoices FOR EACH ROW EXECUTE FUNCTION invoice_fixed();
ALTER TABLE work_entries ADD CONSTRAINT work_entries_invoice FOREIGN KEY (invoice_id) REFERENCES invoices(id);
CREATE TABLE credit_notes (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), invoice_id uuid NOT NULL REFERENCES invoices(id), charge_id uuid NOT NULL, number text UNIQUE, amount_minor bigint NOT NULL CHECK (amount_minor>0), currency text NOT NULL, reason text NOT NULL, refund_needed boolean NOT NULL, created_by uuid NOT NULL, issued_by uuid, issued_at timestamptz,
    state text NOT NULL CHECK (state IN ('DRAFT','ISSUED','CANCELLED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
ALTER TABLE credit_notes DROP CONSTRAINT credit_notes_number_key, ADD UNIQUE (workspace_id,number);
CREATE TRIGGER credit_notes_guard BEFORE UPDATE OR DELETE ON credit_notes FOR EACH ROW EXECUTE FUNCTION domain_state_guard('DRAFT>ISSUED,DRAFT>CANCELLED');

-- A charge is one amount a client may approve and pay. It has one Payment
-- quote, one authority and at most one allocation; the amounts below it are
-- read from Payment, never computed here.
CREATE TABLE charges (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), invoice_id uuid NOT NULL REFERENCES invoices(id), mandate_id uuid NOT NULL REFERENCES mandates(id), sequence int NOT NULL, label text NOT NULL, component text NOT NULL CHECK (component IN ('RETAINER','APPOINTMENT','MILESTONE','REPORT','VISIT','EXPENSE')), amount_minor bigint NOT NULL CHECK (amount_minor>0), currency text NOT NULL, due_on date NOT NULL, digest text NOT NULL, approved_by text NOT NULL DEFAULT '', approved_at timestamptz, reason text NOT NULL DEFAULT '', payee_id uuid REFERENCES payees(id), authority_until timestamptz, intent_id uuid UNIQUE, allocation_id uuid UNIQUE, line_id uuid UNIQUE,
    net_minor bigint NOT NULL DEFAULT 0, released_minor bigint NOT NULL DEFAULT 0, reserved_minor bigint NOT NULL DEFAULT 0, paid_out_minor bigint NOT NULL DEFAULT 0, refunded_minor bigint NOT NULL DEFAULT 0, line_state text NOT NULL DEFAULT '', checked_at timestamptz, disputed_at timestamptz, dispute text NOT NULL DEFAULT '', reminded_at timestamptz,
    state text NOT NULL CHECK (state IN ('PROPOSED','APPROVED','COLLECTING','UNKNOWN','PAID','PAID_EXTERNAL','DECLINED','FAILED','CANCELLED','REVERSED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (invoice_id,sequence), CHECK (state NOT IN ('PAID','REVERSED') OR allocation_id IS NOT NULL), CHECK (net_minor BETWEEN 0 AND amount_minor AND released_minor>=0 AND paid_out_minor>=0 AND refunded_minor BETWEEN 0 AND amount_minor));
CREATE INDEX charges_check ON charges (checked_at NULLS FIRST) WHERE state IN ('COLLECTING','UNKNOWN','PAID');
CREATE INDEX charges_due ON charges (due_on) WHERE state IN ('PROPOSED','APPROVED') AND reminded_at IS NULL;
CREATE TRIGGER charges_guard BEFORE UPDATE OR DELETE ON charges FOR EACH ROW EXECUTE FUNCTION domain_state_guard('PROPOSED>APPROVED,PROPOSED>DECLINED,PROPOSED>CANCELLED,DECLINED>CANCELLED,DECLINED>PROPOSED,APPROVED>COLLECTING,APPROVED>CANCELLED,APPROVED>PAID_EXTERNAL,PROPOSED>PAID_EXTERNAL,COLLECTING>UNKNOWN,COLLECTING>PAID,COLLECTING>FAILED,UNKNOWN>PAID,UNKNOWN>FAILED,UNKNOWN>COLLECTING,PAID>REVERSED,REVERSED>PAID,FAILED>PAID,APPROVED>FAILED');
ALTER TABLE credit_notes ADD FOREIGN KEY (charge_id) REFERENCES charges(id);
CREATE TABLE external_payments (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), charge_id uuid NOT NULL REFERENCES charges(id), amount_minor bigint NOT NULL CHECK (amount_minor>0), currency text NOT NULL, method text NOT NULL CHECK (method IN ('BANK_TRANSFER','CASH','CHEQUE','CARD_TERMINAL','OTHER')), reference text NOT NULL, paid_on date NOT NULL, media_id uuid NOT NULL, sha256 text NOT NULL, recorded_by uuid NOT NULL, decided_by text NOT NULL DEFAULT '', decided_at timestamptz, reason text NOT NULL DEFAULT '',
    state text NOT NULL CHECK (state IN ('RECORDED','CONFIRMED','REJECTED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE UNIQUE INDEX external_payments_reference ON external_payments (workspace_id,method,reference) WHERE state<>'REJECTED';
CREATE UNIQUE INDEX external_payments_charge ON external_payments (charge_id) WHERE state<>'REJECTED';
CREATE TRIGGER external_payments_guard BEFORE UPDATE OR DELETE ON external_payments FOR EACH ROW EXECUTE FUNCTION domain_state_guard('RECORDED>CONFIRMED,RECORDED>REJECTED');
CREATE TABLE refunds (
    id uuid PRIMARY KEY, workspace_id uuid NOT NULL REFERENCES workspaces(id), charge_id uuid NOT NULL REFERENCES charges(id), amount_minor bigint NOT NULL CHECK (amount_minor>0), currency text NOT NULL, state text NOT NULL, checked_at timestamptz NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX refunds_charge ON refunds (charge_id);
CREATE TABLE payouts (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), charge_id uuid NOT NULL REFERENCES charges(id), payee_id uuid NOT NULL REFERENCES payees(id), amount_minor bigint NOT NULL CHECK (amount_minor>0), currency text NOT NULL, requested_by uuid NOT NULL REFERENCES domain_accounts(id), approved_by uuid REFERENCES domain_accounts(id), approved_at timestamptz, approval_id uuid UNIQUE, payout_id uuid UNIQUE, provider_state text NOT NULL DEFAULT '', reason text NOT NULL DEFAULT '', checked_at timestamptz,
    state text NOT NULL CHECK (state IN ('REQUESTED','APPROVED','REJECTED','SUBMITTED','UNKNOWN','PAID','FAILED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE UNIQUE INDEX payouts_open ON payouts (charge_id) WHERE state IN ('REQUESTED','APPROVED','SUBMITTED','UNKNOWN');
CREATE TRIGGER payouts_guard BEFORE UPDATE OR DELETE ON payouts FOR EACH ROW EXECUTE FUNCTION domain_state_guard('REQUESTED>APPROVED,REQUESTED>REJECTED,APPROVED>REJECTED,APPROVED>SUBMITTED,APPROVED>UNKNOWN,UNKNOWN>SUBMITTED,UNKNOWN>PAID,UNKNOWN>FAILED,SUBMITTED>PAID,SUBMITTED>FAILED,SUBMITTED>UNKNOWN,PAID>FAILED');

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN IF EXISTS(SELECT FROM invoices) OR EXISTS(SELECT FROM work_entries) THEN RAISE EXCEPTION 'practice records exist; recover forward instead'; END IF; END $$;
-- +goose StatementEnd
DROP TABLE payouts,refunds,external_payments,credit_notes,charges;
ALTER TABLE work_entries DROP CONSTRAINT work_entries_invoice;
DROP TABLE invoices,document_numbers,identity_checks,payees,tax_rates,accounting_exports,account_codes,leave_requests,work_entries,rates,tasks;
DROP FUNCTION work_entry_fixed();
DROP FUNCTION invoice_fixed();
