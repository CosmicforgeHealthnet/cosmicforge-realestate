-- +goose Up
-- Older dossiers contain a single combined file or unlabelled supporting
-- documents. Retain the original evidence type for those submissions.
ALTER TABLE provider_workspace_verification_cases
 ADD COLUMN evidence_types text[] NOT NULL DEFAULT '{}',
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

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS (SELECT FROM provider_workspace_verification_cases WHERE cardinality(evidence_types)>0) THEN
  RAISE EXCEPTION 'retain submitted legal evidence classifications';
 END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE provider_workspace_verification_cases DROP COLUMN evidence_types;
