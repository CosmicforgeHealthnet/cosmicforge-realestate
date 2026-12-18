-- +goose Up
ALTER TABLE business_project_authorizations
 ADD COLUMN handover jsonb,
 ADD COLUMN handover_by uuid REFERENCES business_accounts(id),
 ADD COLUMN handover_at timestamptz,
 ADD COLUMN handover_approval_id uuid UNIQUE,
 ADD FOREIGN KEY (organisation_id,handover_approval_id) REFERENCES approval_requests(organisation_id,id),
 ADD CHECK((handover_approval_id IS NULL)=(handover IS NULL)),
 ADD CHECK (num_nonnulls(handover,handover_by,handover_at) IN (0,3)),
 ADD CHECK (handover IS NULL OR (schedule IS NOT NULL AND state='APPROVED'
 AND handover->'handover'->>'state'='APPROVED'
 AND handover->'handover'->'outcome'->>'schedule_digest'=schedule->>'digest'
 AND handover->'handover'->'outcome'->>'grant_id'=id::text
 AND handover->'handover'->'outcome'->>'contract_id'=contract_id::text) IS TRUE);
-- +goose StatementBegin
CREATE FUNCTION protect_project_handover() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.handover IS NOT NULL THEN RAISE EXCEPTION 'retain source handover and commitment' USING ERRCODE='23514'; END IF;
 IF TG_OP='DELETE' THEN RETURN OLD; END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER project_handover_fixed BEFORE UPDATE OR DELETE ON business_project_authorizations FOR EACH ROW EXECUTE FUNCTION protect_project_handover();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM business_project_authorizations WHERE handover IS NOT NULL) THEN RAISE EXCEPTION 'retain project acceptance'; END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER project_handover_fixed ON business_project_authorizations;
DROP FUNCTION protect_project_handover();
ALTER TABLE business_project_authorizations DROP COLUMN handover,DROP COLUMN handover_by,DROP COLUMN handover_at,DROP COLUMN handover_approval_id;
