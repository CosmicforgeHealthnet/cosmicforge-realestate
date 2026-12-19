-- +goose Up
-- Never deliver recovery links, change accounts or revoke sessions from
-- this queue. Only the separate mailbox challenge proves possession.
CREATE TABLE provider_mailbox_reviews (
 id uuid PRIMARY KEY,
 account_id uuid NOT NULL REFERENCES domain_accounts(id),
 requested_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 next_attempt timestamptz DEFAULT clock_timestamp(),
 attempts int NOT NULL DEFAULT 0 CHECK(attempts BETWEEN 0 AND 6),
 state text NOT NULL DEFAULT 'PENDING' CHECK(state IN ('PENDING','REFERRED','INACTIVE','EXHAUSTED')),
 admin_case uuid UNIQUE,
 CHECK((state='PENDING')=(next_attempt IS NOT NULL)),
 CHECK((state='REFERRED')=(admin_case IS NOT NULL))
);
CREATE INDEX mailbox_review_recent ON provider_mailbox_reviews(account_id,requested_at);
CREATE INDEX mailbox_review_due ON provider_mailbox_reviews(next_attempt,id) WHERE next_attempt IS NOT NULL;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_mailbox_reviews) THEN
  RAISE EXCEPTION 'retain mailbox referral history';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE provider_mailbox_reviews;
