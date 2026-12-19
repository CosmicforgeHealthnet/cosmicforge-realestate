-- +goose Up
-- Keep the event binding through outbox compaction. Account IDs and case
-- evidence never leave on the broker.
CREATE TABLE provider_restriction_notices (
 event_id uuid PRIMARY KEY,
 category_case_id uuid NOT NULL REFERENCES provider_category_verification_cases(id),
 grant_version bigint NOT NULL CHECK(grant_version>0),
 expires_at timestamptz NOT NULL,
 UNIQUE(category_case_id,grant_version)
);
-- +goose StatementBegin
CREATE FUNCTION queue_provider_restriction_notices() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE ws uuid;
BEGIN
 IF NEW.event_type='artisan.restriction.changed.v1' THEN
   IF NEW.payload->>'state'='SUSPENDED' THEN
     INSERT INTO provider_restriction_notices(event_id,category_case_id,grant_version,expires_at)
     SELECT NEW.event_id,r.category_case_id,r.grant_version,NEW.created_at+interval '1 day'
     FROM provider_feedback_restrictions r WHERE r.category_case_id=NEW.aggregate_id AND r.grant_version=(NEW.payload->>'version')::bigint;
   END IF;
   SELECT workspace_id INTO ws FROM provider_category_verification_cases WHERE id=NEW.aggregate_id;
 ELSE
   SELECT f.workspace_id INTO ws FROM provider_remediation_cases r JOIN provider_feedback f ON f.id=r.report_id WHERE r.id=NEW.aggregate_id;
 END IF;
 INSERT INTO provider_activity_notices(event_id,recipient_id,workspace_id,template_key,category,expires_at)
 SELECT NEW.event_id,m.account_id,m.workspace_id,'artisan.provider_dispute','TRANSACTIONAL',NEW.created_at+interval '1 day'
 FROM provider_workspace_memberships m WHERE m.workspace_id=ws AND m.membership='OWNER'
 ON CONFLICT(event_id,recipient_id) DO NOTHING;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER provider_restriction_outbox AFTER INSERT ON outbox_events FOR EACH ROW
 WHEN(NEW.producer='artisan-service' AND NEW.event_type IN ('artisan.restriction.changed.v1','artisan.remediation.changed.v1'))
 EXECUTE FUNCTION queue_provider_restriction_notices();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_restriction_notices) THEN RAISE EXCEPTION 'retain restriction source records'; END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER provider_restriction_outbox ON outbox_events;
DROP FUNCTION queue_provider_restriction_notices();
DROP TABLE provider_restriction_notices;
