-- +goose Up
ALTER TABLE auth_sessions ADD COLUMN provider_step_up_at timestamptz;
ALTER TABLE provider_email_challenges
    ADD COLUMN purpose text NOT NULL DEFAULT 'ACCESS' CHECK (purpose IN ('ACCESS','STEP_UP')),
    ADD COLUMN bound_session_id uuid REFERENCES auth_sessions(id),
    ADD CONSTRAINT provider_email_challenge_binding CHECK ((purpose='STEP_UP') = (bound_session_id IS NOT NULL));

CREATE INDEX provider_email_challenges_session ON provider_email_challenges (bound_session_id,created_at DESC) WHERE purpose='STEP_UP';

-- +goose Down
DELETE FROM provider_email_challenges WHERE purpose='STEP_UP';
DROP INDEX provider_email_challenges_session;
ALTER TABLE provider_email_challenges DROP COLUMN bound_session_id, DROP COLUMN purpose;
ALTER TABLE auth_sessions DROP COLUMN provider_step_up_at;
