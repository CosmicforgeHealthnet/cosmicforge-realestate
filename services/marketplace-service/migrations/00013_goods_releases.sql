-- +goose Up
CREATE TABLE commerce_goods_releases (
 shipment_id uuid PRIMARY KEY,
 checkout_id uuid NOT NULL REFERENCES commerce_collections(checkout_id),
 line_ref uuid NOT NULL,
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 evidence_id uuid NOT NULL UNIQUE,
 evidence_digest text NOT NULL,
 expires_at timestamptz NOT NULL,
 journal_ref uuid UNIQUE,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX commerce_release_history ON commerce_goods_releases(checkout_id);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM commerce_goods_releases) THEN
  RAISE EXCEPTION 'retain buyer release evidence';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE commerce_goods_releases;
