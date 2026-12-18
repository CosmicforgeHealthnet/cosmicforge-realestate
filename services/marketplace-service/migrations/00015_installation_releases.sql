-- +goose Up
CREATE TABLE commerce_installation_releases (
 booking_id uuid PRIMARY KEY,
 checkout_id uuid NOT NULL REFERENCES commerce_collections(checkout_id),
 line_ref uuid NOT NULL,
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 evidence_id uuid NOT NULL UNIQUE,
 evidence_digest text NOT NULL,
 evidence_registered boolean NOT NULL DEFAULT false,
 expires_at timestamptz NOT NULL,
 journal_ref uuid UNIQUE,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX commerce_installation_history ON commerce_installation_releases(checkout_id);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM commerce_installation_releases) THEN
  RAISE EXCEPTION 'retain installation release evidence';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE commerce_installation_releases;
