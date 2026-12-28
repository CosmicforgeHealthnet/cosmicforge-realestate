-- Sign-in uses one-time codes only. Accounts, contacts, sessions, factors and
-- history are untouched; the password hashes are the only data that goes.
-- PASSWORD stays an allowed value for sessions and challenges already recorded.
-- +goose Up
ALTER TABLE auth_sessions
    DROP CONSTRAINT auth_sessions_auth_method_check,
    ADD CONSTRAINT auth_sessions_auth_method_check CHECK (auth_method IN ('PASSWORD','EMAIL_OTP','PHONE_OTP','OAUTH'));
ALTER TABLE auth_challenges
    DROP CONSTRAINT auth_challenges_purpose_check,
    ADD CONSTRAINT auth_challenges_purpose_check CHECK (purpose IN ('EMAIL_VERIFICATION','PHONE_VERIFICATION','EMAIL_CHANGE',
        'PHONE_CHANGE','PASSWORD_RESET','LOGIN_OTP','LOGIN_MFA','MFA_CODE','STEP_UP_CODE','COMPANY_LINK'));
UPDATE auth_challenges SET invalidated_at=clock_timestamp()
WHERE consumed_at IS NULL AND invalidated_at IS NULL
    AND (purpose='PASSWORD_RESET' OR purpose='LOGIN_MFA' AND context->>'auth_method'='PASSWORD');
ALTER TABLE owner_accounts DROP COLUMN password_hash, DROP COLUMN password_changed_at;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT FROM owner_accounts) THEN RAISE EXCEPTION 'accounts no longer have passwords to restore'; END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE owner_accounts
    ADD COLUMN password_hash text NOT NULL CHECK (password_hash LIKE '$argon2id$%'),
    ADD COLUMN password_changed_at timestamptz NOT NULL;
ALTER TABLE auth_challenges
    DROP CONSTRAINT auth_challenges_purpose_check,
    ADD CONSTRAINT auth_challenges_purpose_check CHECK (purpose IN ('EMAIL_VERIFICATION','PHONE_VERIFICATION','EMAIL_CHANGE',
        'PHONE_CHANGE','PASSWORD_RESET','LOGIN_OTP','LOGIN_MFA','MFA_CODE','STEP_UP_CODE'));
ALTER TABLE auth_sessions
    DROP CONSTRAINT auth_sessions_auth_method_check,
    ADD CONSTRAINT auth_sessions_auth_method_check CHECK (auth_method IN ('PASSWORD','PHONE_OTP','OAUTH'));
