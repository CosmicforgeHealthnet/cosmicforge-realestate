-- +goose Up
CREATE TABLE rental_return_reviews (
 return_id uuid PRIMARY KEY,
 quote_id uuid NOT NULL REFERENCES locked_quotes(quote_id),
 allocation_id uuid NOT NULL REFERENCES allocation_snapshots(allocation_id),
 line_id uuid NOT NULL REFERENCES allocation_lines(line_id),
 fingerprint text NOT NULL,
 snapshot jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 decision text CHECK(decision IN ('APPROVED','DECLINED')),
 admin_case uuid UNIQUE,
 decision_fingerprint text,
 decision_snapshot jsonb,
 decided_at timestamptz,
 CHECK(num_nonnulls(decision,admin_case,decision_fingerprint,decision_snapshot,decided_at) IN (0,5))
);
CREATE UNIQUE INDEX rental_active_review ON rental_return_reviews(quote_id) WHERE decision IS DISTINCT FROM 'DECLINED';
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM rental_return_reviews) THEN
  RAISE EXCEPTION 'retain rental deposit reviews';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE rental_return_reviews;
