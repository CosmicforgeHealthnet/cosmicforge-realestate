-- +goose Up
CREATE TABLE admin_provider_enforcement(
 case_id uuid PRIMARY KEY REFERENCES review_cases(id),
 payload jsonb NOT NULL,
 attempts integer NOT NULL DEFAULT 0,
 next_attempt timestamptz DEFAULT now(),
 receipt jsonb,
 confirmed_at timestamptz,
 CHECK((confirmed_at IS NULL)=(receipt IS NULL))
);
CREATE INDEX admin_provider_due ON admin_provider_enforcement(next_attempt) WHERE next_attempt IS NOT NULL;
CREATE INDEX admin_provider_review ON review_cases(created_at,id) WHERE source_service='artisan-service';
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM admin_provider_enforcement) THEN RAISE EXCEPTION 'retain provider enforcement records'; END IF;
END
$$;
-- +goose StatementEnd
DROP INDEX admin_provider_review;
DROP TABLE admin_provider_enforcement;
