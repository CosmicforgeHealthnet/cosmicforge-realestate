-- +goose Up
-- Record the effects of a decision without retaining a second copy of
-- either the original or the corrected name. Legacy outcomes stay as-is.
CREATE TABLE provider_privacy_outcomes (
 request_id uuid PRIMARY KEY REFERENCES provider_privacy_requests(id),
 applied_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 action text NOT NULL CHECK(action IN ('CORRECT','RESTRICT','ERASE')),
 account_version bigint NOT NULL CHECK(account_version>0),
 profile_version bigint,
 optional_contact_blocked boolean NOT NULL,
 assistance_revoked boolean NOT NULL,
 unlisted boolean NOT NULL,
 display_name_erased boolean NOT NULL,
 retired_exports integer NOT NULL CHECK(retired_exports>=0),
 CHECK(action='CORRECT' OR (optional_contact_blocked AND assistance_revoked AND unlisted)),
 CHECK(action<>'ERASE' OR display_name_erased)
);
CREATE TRIGGER immutable_privacy_outcome BEFORE UPDATE OR DELETE ON provider_privacy_outcomes
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE INDEX provider_timesheet_export ON artisan_timesheets(submitted_by,id DESC);
CREATE INDEX provider_worker_history ON provider_staff(account_id,id DESC);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_privacy_outcomes) THEN
  RAISE EXCEPTION 'retain applied privacy outcomes';
 END IF;
END $$;
-- +goose StatementEnd
DROP INDEX provider_timesheet_export,provider_worker_history;
DROP TABLE provider_privacy_outcomes;
