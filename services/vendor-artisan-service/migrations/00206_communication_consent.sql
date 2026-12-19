-- +goose Up
ALTER TABLE provider_communication_grants
 ADD COLUMN peer_grant_id uuid,
 ADD COLUMN consent_version bigint NOT NULL DEFAULT 0 CHECK(consent_version>=0),
 ADD COLUMN consent_voice boolean NOT NULL DEFAULT false,
 ADD COLUMN consent_video boolean NOT NULL DEFAULT false,
 ADD COLUMN consent_direct boolean NOT NULL DEFAULT false,
 ADD CONSTRAINT communication_grant_context_pair UNIQUE(context_id,id),
 ADD CONSTRAINT communication_consent_peer FOREIGN KEY(context_id,peer_grant_id) REFERENCES provider_communication_grants(context_id,id),
 ADD CONSTRAINT communication_consent_scope CHECK(peer_grant_id IS DISTINCT FROM id AND
 ((peer_grant_id IS NOT NULL AND consent_version>0) OR NOT (consent_voice OR consent_video OR consent_direct)));
CREATE INDEX communication_member_history ON provider_communication_grants(member_domain,member_id,id DESC)
 WHERE state IN ('PENDING_AUTHORITY','ACTIVE');

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_communication_grants WHERE consent_version>0 AND state<>'REVOKED' AND expires_at>now()) THEN
 RAISE EXCEPTION 'retain active communication consent and revocation versions';
 END IF;
END $$;
-- +goose StatementEnd
DROP INDEX communication_member_history;
ALTER TABLE provider_communication_grants DROP CONSTRAINT communication_consent_peer;
ALTER TABLE provider_communication_grants DROP CONSTRAINT communication_grant_context_pair, DROP CONSTRAINT communication_consent_scope,
 DROP COLUMN peer_grant_id, DROP COLUMN consent_version, DROP COLUMN consent_voice, DROP COLUMN consent_video, DROP COLUMN consent_direct;
