-- +goose Up
-- Existing access grants retain their original semantics. A case grant
-- always has a closing time, including if its source becomes unavailable.
ALTER TABLE access_policies ADD COLUMN case_id uuid, ADD COLUMN expires_at timestamptz,
 ADD CONSTRAINT access_case_expiry CHECK ((case_id IS NULL)=(expires_at IS NULL)
 AND (expires_at IS NULL OR expires_at>created_at AND isfinite(expires_at)));
CREATE INDEX access_case_due ON access_policies(expires_at,policy_id) WHERE revoked_at IS NULL AND expires_at IS NOT NULL;

CREATE TABLE media_case_holds (
 media_id uuid NOT NULL REFERENCES media_objects(media_id),
 case_id uuid NOT NULL,
 source_service text NOT NULL,
 placed_at timestamptz NOT NULL,
 released_at timestamptz,
 PRIMARY KEY(media_id,case_id,source_service),
 CHECK(released_at IS NULL OR released_at>=placed_at)
);
CREATE INDEX media_case_active ON media_case_holds(media_id) WHERE released_at IS NULL;
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM access_policies WHERE case_id IS NOT NULL)
 OR EXISTS(SELECT FROM media_case_holds) THEN
  RAISE EXCEPTION 'retain case access and evidence holds';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE media_case_holds;
DROP INDEX access_case_due;
ALTER TABLE access_policies DROP CONSTRAINT access_case_expiry,DROP COLUMN case_id,DROP COLUMN expires_at;
