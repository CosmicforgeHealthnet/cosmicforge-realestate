-- +goose Up
-- Evidence is an opaque attestation, not a platform identity. Remember use
-- within the controller even when the receipt link or contact is erased.
CREATE TABLE provider_crm_evidence (
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 evidence_ref uuid NOT NULL,
 kind text NOT NULL CHECK(kind IN ('HISTORICAL','GRANTED','REVOKED','RECEIPT')),
 bound_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace_id,evidence_ref)
);
-- Historical references may have been used across roles. Preserve every
-- original consent row while making its evidence ineligible for future use.
INSERT INTO provider_crm_evidence(workspace_id,evidence_ref,kind)
 SELECT c.workspace_id,e.evidence_ref,'HISTORICAL' FROM provider_crm_contacts c
 JOIN (SELECT contact_id,evidence_ref FROM provider_crm_consent
       UNION ALL SELECT contact_id,evidence_ref FROM vendor_crm_receipts) e ON e.contact_id=c.id
 ON CONFLICT DO NOTHING;
CREATE TRIGGER fixed_crm_evidence BEFORE UPDATE OR DELETE ON provider_crm_evidence
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose StatementBegin
CREATE FUNCTION bind_crm_evidence() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE action_kind text;
BEGIN
 IF TG_TABLE_NAME='vendor_crm_receipts' THEN
  action_kind:='RECEIPT';
 ELSE
  action_kind:=NEW.decision;
 END IF;
 INSERT INTO provider_crm_evidence(workspace_id,evidence_ref,kind)
  SELECT workspace_id,NEW.evidence_ref,action_kind FROM provider_crm_contacts WHERE id=NEW.contact_id
  ON CONFLICT DO NOTHING;
 IF NOT FOUND THEN RAISE EXCEPTION 'a new evidence reference is required' USING ERRCODE='23505'; END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER bind_crm_permission AFTER INSERT ON provider_crm_consent
 FOR EACH ROW EXECUTE FUNCTION bind_crm_evidence();
CREATE TRIGGER bind_crm_receipt AFTER INSERT ON vendor_crm_receipts
 FOR EACH ROW EXECUTE FUNCTION bind_crm_evidence();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_crm_evidence WHERE kind<>'HISTORICAL') THEN RAISE EXCEPTION 'retain consent evidence history'; END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER bind_crm_permission ON provider_crm_consent;
DROP TRIGGER bind_crm_receipt ON vendor_crm_receipts;
DROP FUNCTION bind_crm_evidence();
DROP TABLE provider_crm_evidence;
