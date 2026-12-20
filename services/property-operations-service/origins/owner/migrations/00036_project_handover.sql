-- +goose Up
ALTER TABLE owner_project_authorizations
 ADD COLUMN handover jsonb,
 ADD COLUMN handover_by uuid REFERENCES owner_accounts(account_id),
 ADD COLUMN handover_at timestamptz,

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
CREATE TRIGGER project_handover_fixed BEFORE UPDATE OR DELETE ON owner_project_authorizations FOR EACH ROW EXECUTE FUNCTION protect_project_handover();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM owner_project_authorizations WHERE handover IS NOT NULL) THEN RAISE EXCEPTION 'retain project acceptance'; END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER project_handover_fixed ON owner_project_authorizations;
DROP FUNCTION protect_project_handover();
ALTER TABLE owner_project_authorizations DROP COLUMN handover,DROP COLUMN handover_by,DROP COLUMN handover_at;
