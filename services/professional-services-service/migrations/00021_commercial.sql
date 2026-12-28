-- +goose Up
-- Plans, subscriptions and metered features. Payment holds every amount of
-- money and its own commission policy; nothing here carries a default rate,
-- and no feature is limited until an administrator says so.
CREATE TABLE plans (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, code text NOT NULL, revision int NOT NULL, name text NOT NULL, description text NOT NULL, audience text NOT NULL CHECK (audience IN ('PERSONAL','FIRM','INSTITUTION')), workspace_id uuid REFERENCES workspaces(id), country text NOT NULL, currency text NOT NULL, price_minor bigint NOT NULL CHECK (price_minor>0), tax_note text NOT NULL, months int NOT NULL CHECK (months BETWEEN 1 AND 36), trial_days int NOT NULL CHECK (trial_days BETWEEN 0 AND 90), grace_days int NOT NULL CHECK (grace_days BETWEEN 0 AND 60),
    limits jsonb NOT NULL, reference text NOT NULL, effective_on date NOT NULL, moves_existing_on date, enabled boolean NOT NULL DEFAULT false, published_by uuid NOT NULL, state text NOT NULL CHECK (state IN ('CURRENT','REPLACED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (code,revision));
CREATE UNIQUE INDEX plans_current ON plans (code) WHERE state='CURRENT';
CREATE TRIGGER plans_guard BEFORE UPDATE OR DELETE ON plans FOR EACH ROW EXECUTE FUNCTION domain_state_guard('CURRENT>REPLACED');
-- +goose StatementBegin
CREATE FUNCTION plan_terms_fixed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF (to_jsonb(NEW)-'{state,enabled,version,updated_at}'::text[]) <> (to_jsonb(OLD)-'{state,enabled,version,updated_at}'::text[]) THEN RAISE EXCEPTION 'published plan terms are fixed' USING ERRCODE='23514'; END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER plan_terms_fixed BEFORE UPDATE ON plans FOR EACH ROW EXECUTE FUNCTION plan_terms_fixed();
CREATE TABLE feature_gates (feature text PRIMARY KEY, gated boolean NOT NULL, free_limit int NOT NULL CHECK (free_limit>=0), reference text NOT NULL, updated_by uuid NOT NULL, updated_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE subscriptions (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), plan_id uuid NOT NULL REFERENCES plans(id), code text NOT NULL, period_start timestamptz, period_end timestamptz, trialled boolean NOT NULL DEFAULT false, cancel_at_end boolean NOT NULL DEFAULT false, started_by uuid NOT NULL REFERENCES domain_accounts(id), reason text NOT NULL DEFAULT '',
    state text NOT NULL CHECK (state IN ('TRIAL','PENDING','ACTIVE','PAST_DUE','CANCELLED','EXPIRED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), CHECK (state NOT IN ('TRIAL','ACTIVE','PAST_DUE') OR period_end IS NOT NULL));
CREATE UNIQUE INDEX subscriptions_live ON subscriptions (workspace_id) WHERE state IN ('TRIAL','PENDING','ACTIVE','PAST_DUE');
CREATE INDEX subscriptions_end ON subscriptions (period_end) WHERE state IN ('TRIAL','ACTIVE','PAST_DUE');
CREATE TRIGGER subscriptions_guard BEFORE UPDATE OR DELETE ON subscriptions FOR EACH ROW EXECUTE FUNCTION domain_state_guard('TRIAL>ACTIVE,TRIAL>EXPIRED,TRIAL>CANCELLED,PENDING>ACTIVE,PENDING>EXPIRED,PENDING>CANCELLED,ACTIVE>PAST_DUE,ACTIVE>CANCELLED,PAST_DUE>ACTIVE,PAST_DUE>CANCELLED,PAST_DUE>EXPIRED');
CREATE TABLE subscription_bills (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), subscription_id uuid NOT NULL REFERENCES subscriptions(id), plan_id uuid NOT NULL REFERENCES plans(id), amount_minor bigint NOT NULL CHECK (amount_minor>0), currency text NOT NULL, country text NOT NULL, digest text NOT NULL, due_at timestamptz NOT NULL, approved_by uuid REFERENCES domain_accounts(id), approved_at timestamptz, expires_at timestamptz, payer_email text NOT NULL DEFAULT '', intent_id uuid UNIQUE, allocation_id uuid UNIQUE, paid_at timestamptz, period_start timestamptz, period_end timestamptz, checked_at timestamptz,
    state text NOT NULL CHECK (state IN ('DUE','COLLECTING','PAID','FAILED','VOID','REVERSED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), CHECK (state<>'PAID' OR allocation_id IS NOT NULL));
CREATE UNIQUE INDEX subscription_bills_open ON subscription_bills (subscription_id) WHERE state IN ('DUE','COLLECTING');
CREATE INDEX subscription_bills_workspace ON subscription_bills (workspace_id,id DESC);
CREATE INDEX subscription_bills_check ON subscription_bills (checked_at) WHERE state IN ('COLLECTING','PAID');
CREATE TRIGGER subscription_bills_guard BEFORE UPDATE OR DELETE ON subscription_bills FOR EACH ROW EXECUTE FUNCTION domain_state_guard('DUE>COLLECTING,DUE>VOID,COLLECTING>PAID,COLLECTING>FAILED,PAID>REVERSED');
CREATE TABLE usage_events (workspace_id uuid NOT NULL REFERENCES workspaces(id), feature text NOT NULL, event_key text NOT NULL, amount int NOT NULL CHECK (amount>0), month date NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (workspace_id,feature,event_key));
CREATE TRIGGER usage_events_fixed BEFORE UPDATE OR DELETE ON usage_events FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
CREATE TABLE usage_totals (workspace_id uuid NOT NULL REFERENCES workspaces(id), feature text NOT NULL, month date NOT NULL, used bigint NOT NULL, PRIMARY KEY (workspace_id,feature,month));
CREATE TABLE benchmark_consents (workspace_id uuid PRIMARY KEY REFERENCES workspaces(id), given_by uuid NOT NULL, statement text NOT NULL, created_at timestamptz NOT NULL DEFAULT now());

-- +goose Down
-- +goose StatementBegin
DO $guard$ BEGIN
    IF EXISTS (SELECT FROM subscriptions) OR EXISTS (SELECT FROM usage_events) THEN RAISE EXCEPTION 'commercial records exist; use verified recovery'; END IF;
END $guard$;
-- +goose StatementEnd
DROP TABLE benchmark_consents,usage_totals,usage_events,subscription_bills,subscriptions,feature_gates,plans;
DROP FUNCTION plan_terms_fixed();
