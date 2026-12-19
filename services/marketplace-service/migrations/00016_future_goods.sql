-- +goose Up
CREATE TABLE commerce_goods_schedules (
 id uuid PRIMARY KEY,
 account_id uuid NOT NULL REFERENCES domain_accounts(id),
 demand jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX goods_schedule_owner ON commerce_goods_schedules(account_id,id DESC);
CREATE TABLE commerce_schedule_checkouts (
 schedule_id uuid NOT NULL REFERENCES commerce_goods_schedules(id),
 occurrence int NOT NULL CHECK(occurrence BETWEEN 1 AND 52),
 checkout_id uuid NOT NULL UNIQUE REFERENCES commerce_checkouts(id),
 terms_digest text NOT NULL CHECK(terms_digest ~ '^[0-9a-f]{64}$'),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(schedule_id,occurrence)
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM commerce_goods_schedules) THEN
  RAISE EXCEPTION 'retain scheduled purchase terms and checkout references';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE commerce_schedule_checkouts,commerce_goods_schedules;
