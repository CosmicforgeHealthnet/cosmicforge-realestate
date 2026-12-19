-- +goose Up
ALTER TABLE provider_email_challenges DROP CONSTRAINT provider_email_challenges_purpose_check,
 DROP CONSTRAINT provider_email_challenge_binding,
 ADD CONSTRAINT provider_email_challenges_purpose_check CHECK(purpose IN ('ACCESS','STEP_UP','EMAIL_CHANGE','RECOVERY')),
 ADD CONSTRAINT provider_email_challenge_binding CHECK((purpose IN ('STEP_UP','EMAIL_CHANGE'))=(bound_session_id IS NOT NULL));
CREATE INDEX provider_mailbox_change ON provider_email_challenges(recipient_id,created_at DESC) WHERE purpose='EMAIL_CHANGE';
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_email_challenges WHERE purpose IN ('EMAIL_CHANGE','RECOVERY')) THEN
  RAISE EXCEPTION 'retain mailbox challenges until the cleanup worker has purged them';
 END IF;
END $$;
-- +goose StatementEnd
DROP INDEX provider_mailbox_change;
ALTER TABLE provider_email_challenges DROP CONSTRAINT provider_email_challenges_purpose_check,
 DROP CONSTRAINT provider_email_challenge_binding,
 ADD CONSTRAINT provider_email_challenges_purpose_check CHECK(purpose IN ('ACCESS','STEP_UP')),
 ADD CONSTRAINT provider_email_challenge_binding CHECK((purpose='STEP_UP')=(bound_session_id IS NOT NULL));
