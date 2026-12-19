-- +goose Up
CREATE TABLE artisan_request_alerts (
 request_id uuid NOT NULL REFERENCES artisan_job_requests(id),
 recipient_id uuid NOT NULL REFERENCES domain_accounts(id),
 urgent boolean NOT NULL,
 expires_at timestamptz NOT NULL,
 attempts int NOT NULL DEFAULT 0,
 next_attempt timestamptz NOT NULL DEFAULT now(),
 notification_id uuid UNIQUE,
 delivery_state text CHECK(delivery_state IN ('SENT','FAILED_FINAL','PARTIAL','UNKNOWN')),
 check_after timestamptz NOT NULL DEFAULT now(),
 outcome text CHECK(outcome IN ('ACCEPTED','SUPPRESSED','EXPIRED','INACTIVE','EXHAUSTED')),
 PRIMARY KEY(request_id,recipient_id)
);
CREATE INDEX artisan_alert_due ON artisan_request_alerts(next_attempt) WHERE outcome IS NULL;
-- +goose Down
DROP TABLE artisan_request_alerts;
