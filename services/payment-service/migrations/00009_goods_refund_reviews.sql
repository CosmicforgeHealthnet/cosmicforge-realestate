-- +goose Up
CREATE TABLE goods_refund_reviews(
 return_id uuid PRIMARY KEY,
 quote_id uuid NOT NULL REFERENCES goods_commitments(quote_id),
 allocation_id uuid NOT NULL REFERENCES allocation_snapshots(allocation_id),
 component_ref text NOT NULL,
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 fingerprint text NOT NULL,
 snapshot jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE goods_refund_decisions(
 return_id uuid PRIMARY KEY REFERENCES goods_refund_reviews(return_id),
 admin_case uuid NOT NULL UNIQUE,
 decision text NOT NULL CHECK(decision IN ('APPROVED','DECLINED')),
 fingerprint text NOT NULL,
 snapshot jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX goods_return_caps ON goods_refund_reviews(quote_id,component_ref);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM goods_refund_reviews) THEN
  RAISE EXCEPTION 'retain goods refund authorizations';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE goods_refund_decisions,goods_refund_reviews;
