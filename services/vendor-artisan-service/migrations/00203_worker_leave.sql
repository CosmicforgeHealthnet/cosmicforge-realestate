-- +goose Up
-- The account lock serializes leave with all employers and solo work. Leave is
-- private to the worker. Never collect reasons, medical notes or destinations.
CREATE TABLE artisan_worker_leave (
 id uuid PRIMARY KEY,
 worker_id uuid NOT NULL REFERENCES domain_accounts(id),
 starts_at timestamptz NOT NULL,
 ends_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 cancelled_at timestamptz,
 CHECK (ends_at>starts_at),
 CHECK (cancelled_at IS NULL OR cancelled_at>=created_at)
);
CREATE INDEX artisan_worker_leave_range ON artisan_worker_leave(worker_id,ends_at,starts_at) WHERE cancelled_at IS NULL;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_worker_leave) THEN
  RAISE EXCEPTION 'retain worker leave history';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE artisan_worker_leave;
