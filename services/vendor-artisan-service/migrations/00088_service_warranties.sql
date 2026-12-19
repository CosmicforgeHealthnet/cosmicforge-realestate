-- +goose Up
-- Supplemental issuer obligations. Original workmanship terms never change.
CREATE TABLE artisan_service_warranties (
 id uuid PRIMARY KEY,
 booking_id uuid NOT NULL REFERENCES artisan_service_bookings(id),
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 beneficiary uuid NOT NULL,
 issuer text NOT NULL,
 scope text NOT NULL CHECK(scope IN ('PART','WORKMANSHIP')),
 part text NOT NULL, serial text NOT NULL, batch text NOT NULL,
 terms text NOT NULL, exclusions text NOT NULL,
 transferable boolean NOT NULL,
 response_hours integer NOT NULL CHECK(response_hours BETWEEN 1 AND 8760),
 starts_at timestamptz NOT NULL,
 ends_at timestamptz NOT NULL CHECK(ends_at>starts_at),
 offered_until timestamptz CHECK(offered_until>ends_at),
 offered_to uuid CHECK(offered_to IS NULL OR (offered_to<>beneficiary AND transferable)),
 state text NOT NULL CHECK(state IN ('PROPOSED','ACTIVE','DECLINED','EXPIRED')),
 version bigint NOT NULL DEFAULT 1,
 CHECK(num_nonnulls(offered_to,offered_until)<=1),
 CHECK(state='ACTIVE' OR num_nonnulls(offered_to,offered_until)=0),
 CHECK((scope='PART' AND part<>'' AND (serial<>'' OR batch<>'')) OR (scope='WORKMANSHIP' AND part='' AND serial='' AND batch=''))
);
CREATE UNIQUE INDEX artisan_one_service_warranty ON artisan_service_warranties(booking_id,scope,lower(part),lower(serial),lower(batch)) WHERE state<>'DECLINED';
CREATE UNIQUE INDEX artisan_service_warranty_serial ON artisan_service_warranties(booking_id,lower(serial)) WHERE state<>'DECLINED' AND serial<>'';
CREATE INDEX artisan_service_warranty_buyer ON artisan_service_warranties(beneficiary,id);
CREATE INDEX artisan_service_warranty_transfer ON artisan_service_warranties(offered_to,id) WHERE offered_to IS NOT NULL;
CREATE INDEX artisan_service_warranty_owner ON artisan_service_warranties(workspace_id,id);
CREATE INDEX artisan_service_warranty_due ON artisan_service_warranties(ends_at) WHERE state IN ('ACTIVE','PROPOSED');

CREATE TABLE artisan_service_warranty_history(
 warranty_id uuid NOT NULL REFERENCES artisan_service_warranties(id),
 version bigint NOT NULL, action text NOT NULL, actor_ref uuid,
 beneficiary uuid NOT NULL, ends_at timestamptz NOT NULL, offered_to uuid, offered_until timestamptz,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(), PRIMARY KEY(warranty_id,version)
);
CREATE TRIGGER artisan_service_warranty_history_guard BEFORE UPDATE OR DELETE ON artisan_service_warranty_history
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

ALTER TABLE vendor_warranty_claims DROP CONSTRAINT claim_origin,
 ADD COLUMN service_warranty_id uuid REFERENCES artisan_service_warranties(id),
 ADD COLUMN claimant uuid,
 ADD COLUMN evidence_media_id uuid,
 ADD COLUMN response_due timestamptz,
 ADD COLUMN escalated_at timestamptz,
 ADD CONSTRAINT claim_origin CHECK(num_nonnulls(warranty_id,workmanship_id,service_warranty_id)=1),
 ADD CHECK(service_warranty_id IS NULL OR (claimant IS NOT NULL AND response_due IS NOT NULL AND evidence_media_id IS NOT NULL));
CREATE UNIQUE INDEX artisan_active_service_claim ON vendor_warranty_claims(service_warranty_id) WHERE service_warranty_id IS NOT NULL AND state<>'ACCEPTED';
CREATE INDEX artisan_service_claim_due ON vendor_warranty_claims(response_due) WHERE response_due IS NOT NULL AND escalated_at IS NULL AND state IN ('SUBMITTED','APPEALED');

CREATE TABLE artisan_service_escalations (
 claim_id uuid NOT NULL, version bigint NOT NULL, response_due timestamptz NOT NULL,
 escalated_at timestamptz NOT NULL, PRIMARY KEY(claim_id,version),
 FOREIGN KEY(claim_id,version) REFERENCES vendor_claim_history(claim_id,version)
);
CREATE TRIGGER artisan_service_escalation_guard BEFORE UPDATE OR DELETE ON artisan_service_escalations
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

CREATE VIEW artisan_warranty_jobs AS
 SELECT id AS workmanship_id,NULL::uuid AS service_warranty_id,booking_id FROM artisan_workmanship_warranties
 UNION ALL SELECT NULL,id,booking_id FROM artisan_service_warranties;

ALTER VIEW provider_open_commitments RENAME TO provider_prior_warranty_commitments;
CREATE VIEW provider_open_commitments AS
 SELECT * FROM provider_prior_warranty_commitments
 UNION ALL SELECT w.workspace_id,'ARTISAN','SERVICE_WARRANTY',w.id FROM artisan_service_warranties w
 WHERE state IN ('PROPOSED','ACTIVE') AND ends_at>now()
 UNION ALL SELECT w.workspace_id,'ARTISAN','SERVICE_CLAIM',c.id FROM vendor_warranty_claims c
 JOIN artisan_service_warranties w ON w.id=c.service_warranty_id WHERE c.state<>'ACCEPTED';

-- +goose StatementBegin
CREATE FUNCTION queue_service_warranty_notice() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO provider_activity_notices(event_id,workspace_id,recipient_id,template_key,category,expires_at)
 SELECT NEW.event_id,w.workspace_id,m.account_id,'artisan.provider_warranty','TRANSACTIONAL',NEW.created_at+interval '1 day'
 FROM artisan_service_warranties w JOIN provider_workspace_memberships m ON m.workspace_id=w.workspace_id AND m.membership='OWNER'
 WHERE w.id=(NEW.payload->>'warranty_id')::uuid ON CONFLICT(event_id,recipient_id) DO NOTHING;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER service_warranty_notice AFTER INSERT ON outbox_events FOR EACH ROW
 WHEN (NEW.event_type IN ('artisan.service_warranty.changed.v1','artisan.workmanship_claim.changed.v1'))
 EXECUTE FUNCTION queue_service_warranty_notice();
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM artisan_service_warranties) THEN RAISE EXCEPTION 'retain service coverage and commitments'; END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER service_warranty_notice ON outbox_events;
DROP FUNCTION queue_service_warranty_notice();
DROP VIEW provider_open_commitments;
ALTER VIEW provider_prior_warranty_commitments RENAME TO provider_open_commitments;
DROP VIEW artisan_warranty_jobs;
DROP TABLE artisan_service_escalations;
ALTER TABLE vendor_warranty_claims DROP CONSTRAINT claim_origin,
 DROP COLUMN service_warranty_id, DROP COLUMN claimant, DROP COLUMN evidence_media_id, DROP COLUMN response_due, DROP COLUMN escalated_at,
 ADD CONSTRAINT claim_origin CHECK(num_nonnulls(warranty_id,workmanship_id)=1);
DROP TABLE artisan_service_warranty_history,artisan_service_warranties;
