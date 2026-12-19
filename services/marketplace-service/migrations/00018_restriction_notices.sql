-- +goose Up
CREATE TABLE customer_restriction_sources (
 event_id uuid PRIMARY KEY,
 category_case_id uuid NOT NULL,
 grant_version bigint NOT NULL CHECK(grant_version>0),
 after_buyer uuid,
 expires_at timestamptz NOT NULL,
 next_attempt timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX customer_restriction_due ON customer_restriction_sources(next_attempt);
CREATE TABLE customer_restriction_notices (
 id uuid PRIMARY KEY,
 event_id uuid NOT NULL REFERENCES customer_restriction_sources(event_id),
 buyer_id uuid NOT NULL REFERENCES domain_accounts(id),
 notification_id uuid UNIQUE,
 state text NOT NULL DEFAULT 'PENDING' CHECK(state IN ('PENDING','ACCEPTED','INACTIVE','EXHAUSTED','EXPIRED','SENT','PARTIAL','FAILED_FINAL','SUPPRESSED','UNKNOWN')),
 attempts integer NOT NULL DEFAULT 0,
 polls integer NOT NULL DEFAULT 0,
 next_attempt timestamptz DEFAULT now(),
 expires_at timestamptz NOT NULL,
 UNIQUE(event_id,buyer_id),
 CHECK((state IN ('PENDING','ACCEPTED'))=(next_attempt IS NOT NULL))
);
CREATE INDEX customer_restriction_send ON customer_restriction_notices(next_attempt) WHERE next_attempt IS NOT NULL;
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM customer_restriction_sources) THEN RAISE EXCEPTION 'retain customer safety delivery decisions'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE customer_restriction_notices,customer_restriction_sources;
