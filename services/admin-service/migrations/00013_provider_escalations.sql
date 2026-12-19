-- +goose Up
-- Timers are operational signals. Acknowledgement cannot edit or decide
-- the review case and is recorded separately from a financial approval.
CREATE TABLE admin_provider_escalations (
 case_id uuid PRIMARY KEY REFERENCES review_cases(id),
 opened_version bigint NOT NULL CHECK(opened_version>0),
 opened_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 due_at timestamptz NOT NULL,
 acknowledged_by uuid REFERENCES domain_accounts(id),
 acknowledged_at timestamptz,
 acknowledged_version bigint,
 CHECK(opened_at>=due_at),
 CHECK((acknowledged_by IS NULL)=(acknowledged_at IS NULL)),
 CHECK((acknowledged_by IS NULL)=(acknowledged_version IS NULL)),
 CHECK(acknowledged_version>=opened_version)
);
CREATE TABLE admin_provider_alerts (
 id uuid PRIMARY KEY,
 case_id uuid NOT NULL REFERENCES admin_provider_escalations(case_id),
 recipient_id uuid NOT NULL REFERENCES domain_accounts(id),
 state text NOT NULL DEFAULT 'PENDING' CHECK(state IN ('PENDING','ACCEPTED','SUPPRESSED','INACTIVE','EXHAUSTED','SENT','PARTIAL','FAILED_FINAL','UNKNOWN')),
 attempts integer NOT NULL DEFAULT 0,
 polls integer NOT NULL DEFAULT 0,
 notification_id uuid UNIQUE,
 next_attempt timestamptz DEFAULT now(),
 created_at timestamptz NOT NULL DEFAULT now(),
 CHECK((state IN ('PENDING','ACCEPTED'))=(next_attempt IS NOT NULL)),
 UNIQUE(case_id,recipient_id)
);
CREATE INDEX admin_provider_alert_retry ON admin_provider_alerts(next_attempt,id) WHERE next_attempt IS NOT NULL;
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM admin_provider_escalations) THEN
  RAISE EXCEPTION 'retain overdue provider case history';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE admin_provider_alerts,admin_provider_escalations;
