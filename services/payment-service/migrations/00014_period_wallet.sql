-- +goose Up
-- Every scheduled approval is consumed once and belongs to a single
-- locked post-service quote. No payment secrets or rail mandate.
CREATE TABLE period_wallet_approvals(
 quote_id uuid PRIMARY KEY REFERENCES locked_quotes(quote_id),
 buyer_id uuid NOT NULL,
 booking_id uuid NOT NULL,
 wallet_id uuid NOT NULL REFERENCES wallets(wallet_id),
 pool_id uuid NOT NULL REFERENCES custody_pools(pool_id),
 snapshot jsonb NOT NULL,
 fingerprint text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 due_at timestamptz NOT NULL,
 expires_at timestamptz NOT NULL,
 state text NOT NULL DEFAULT 'SCHEDULED' CHECK(state IN ('SCHEDULED','DEBITED','CANCELLED','EXPIRED','DECLINED')),
 allocation_id uuid UNIQUE REFERENCES allocation_snapshots(allocation_id),
 completed_at timestamptz,
 CHECK((state='DEBITED')=(allocation_id IS NOT NULL)),
 CHECK((state='SCHEDULED')=(completed_at IS NULL)),
 CHECK(expires_at>due_at)
);
CREATE UNIQUE INDEX period_authorization_active ON period_wallet_approvals(booking_id) WHERE state IN ('SCHEDULED','DEBITED');
CREATE INDEX period_authorization_due ON period_wallet_approvals(due_at) WHERE state='SCHEDULED';

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM period_wallet_approvals) THEN RAISE EXCEPTION 'retain scheduled wallet approvals'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE period_wallet_approvals;
