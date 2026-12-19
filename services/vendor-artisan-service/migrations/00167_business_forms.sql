-- +goose Up
-- Explicit business forms stay on the existing legal workspace. Earlier
-- dossiers have no form declaration and keep their original interpretation.
ALTER TABLE provider_workspaces ADD COLUMN business_form text,
 ADD CONSTRAINT business_form_scope CHECK(business_form IS NULL OR
   (legal_type='BUSINESS' AND registration_country IS NOT NULL AND
    business_form IN ('COMPANY','SOLE_PROPRIETORSHIP','PARTNERSHIP','OTHER')));
ALTER TABLE provider_workspace_verification_cases DROP CONSTRAINT provider_legal_evidence_alignment,
 ADD CONSTRAINT provider_legal_evidence_alignment CHECK (
   cardinality(evidence_types)=0 OR (
    cardinality(evidence_types)=cardinality(evidence_media_ids)
    AND array_position(evidence_types,NULL) IS NULL
    AND evidence_types <@ CASE requirement_key WHEN 'IDENTITY' THEN
      ARRAY['IDENTITY_DOCUMENT','CONTACT_ADDRESS','WORK_DETAILS','TAX_REGISTRATION','BUSINESS_LICENCE','BANK_CONFIRMATION']
    ELSE ARRAY['BUSINESS_REGISTRATION_DOCUMENT','REGISTERED_ADDRESS','BENEFICIAL_OWNERS','AUTHORIZED_REPRESENTATIVES','SIGNATORY_AUTHORITY',
      'PROPRIETOR_IDENTITY','PARTNERSHIP_AGREEMENT','CONSTITUTION_DOCUMENT','JURISDICTION_AUTHORITY',
      'TAX_REGISTRATION','BUSINESS_LICENCE','BANK_CONFIRMATION']
    END
   )
 );

-- +goose StatementBegin
CREATE FUNCTION protect_business_form() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='UPDATE' AND NEW.business_form IS DISTINCT FROM OLD.business_form AND
   (EXISTS (SELECT FROM provider_workspace_verification_cases WHERE workspace_id=OLD.id)
    OR EXISTS (SELECT FROM provider_category_verification_cases WHERE workspace_id=OLD.id)) THEN
  RAISE EXCEPTION 'legal form bound to existing verification';
 END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER workspace_business_form_guard BEFORE UPDATE OF business_form ON provider_workspaces
 FOR EACH ROW EXECUTE FUNCTION protect_business_form();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS (SELECT FROM provider_workspaces WHERE business_form IS NOT NULL) THEN
  RAISE EXCEPTION 'preserve declared business forms';
 END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER workspace_business_form_guard ON provider_workspaces;
DROP FUNCTION protect_business_form();
ALTER TABLE provider_workspace_verification_cases DROP CONSTRAINT provider_legal_evidence_alignment,
 ADD CONSTRAINT provider_legal_evidence_alignment CHECK (
   cardinality(evidence_types)=0 OR (
    cardinality(evidence_types)=cardinality(evidence_media_ids)
    AND array_position(evidence_types,NULL) IS NULL
    AND evidence_types <@ CASE requirement_key WHEN 'IDENTITY' THEN
      ARRAY['IDENTITY_DOCUMENT','CONTACT_ADDRESS','WORK_DETAILS','TAX_REGISTRATION','BUSINESS_LICENCE','BANK_CONFIRMATION']
    ELSE ARRAY['BUSINESS_REGISTRATION_DOCUMENT','REGISTERED_ADDRESS','BENEFICIAL_OWNERS','AUTHORIZED_REPRESENTATIVES','SIGNATORY_AUTHORITY',
      'TAX_REGISTRATION','BUSINESS_LICENCE','BANK_CONFIRMATION']
    END
   )
 );
ALTER TABLE provider_workspaces DROP COLUMN business_form;
