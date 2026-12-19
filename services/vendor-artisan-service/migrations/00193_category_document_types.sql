-- +goose Up
-- Existing combined dossiers still pass to Verification under the original label.
ALTER TABLE provider_category_verification_cases
 ADD COLUMN evidence_types text[] NOT NULL DEFAULT '{}',
 ADD CONSTRAINT category_document_types CHECK (
   cardinality(evidence_types)=0 OR (
     cardinality(evidence_types)=cardinality(evidence_media_ids)
     AND array_ndims(evidence_types)=1 AND array_position(evidence_types,NULL) IS NULL
     AND CASE provider_role WHEN 'VENDOR' THEN
        evidence_types <@ ARRAY['PRODUCT_PROVENANCE', 'COMMERCIAL_PERMIT', 'FACILITY_DOCUMENT', 'EQUIPMENT_DOCUMENT', 'PRODUCT_CERTIFICATION', 'PRODUCT_SAFETY'] AND evidence_types @> ARRAY['PRODUCT_PROVENANCE']
     ELSE
        evidence_types <@ ARRAY['TRADE_QUALIFICATION', 'WORK_EXPERIENCE', 'TRADE_REFERENCE', 'PORTFOLIO', 'TRADE_LICENCE', 'CREW_CREDENTIAL', 'TRADE_INSURANCE'] AND evidence_types @> ARRAY['TRADE_QUALIFICATION', 'WORK_EXPERIENCE']
     END
   )
 );

-- +goose StatementBegin
CREATE FUNCTION provider_category_evidence_fixed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 RAISE EXCEPTION 'category evidence must be replaced with a fresh case';
END $$;
-- +goose StatementEnd
CREATE TRIGGER category_evidence_fixed BEFORE UPDATE OF evidence_types, evidence_media_ids ON provider_category_verification_cases
 FOR EACH ROW WHEN (OLD.evidence_types IS DISTINCT FROM NEW.evidence_types OR OLD.evidence_media_ids IS DISTINCT FROM NEW.evidence_media_ids)
 EXECUTE FUNCTION provider_category_evidence_fixed();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_category_verification_cases WHERE cardinality(evidence_types)>0) THEN
  RAISE EXCEPTION 'retain itemized category evidence';
 END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER category_evidence_fixed ON provider_category_verification_cases;
DROP FUNCTION provider_category_evidence_fixed();
ALTER TABLE provider_category_verification_cases DROP COLUMN evidence_types;
