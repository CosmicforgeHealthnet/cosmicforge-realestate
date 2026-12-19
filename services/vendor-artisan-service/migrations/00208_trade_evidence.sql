-- +goose Up
-- The optional trade labels stay on the original role/category proof.
ALTER TABLE provider_category_verification_cases
 DROP CONSTRAINT category_document_types,
 ADD CONSTRAINT category_document_types CHECK (
   cardinality(evidence_types)=0 OR (
     cardinality(evidence_types)=cardinality(evidence_media_ids)
     AND array_ndims(evidence_types)=1 AND array_position(evidence_types,NULL) IS NULL
     AND CASE provider_role WHEN 'VENDOR' THEN
        evidence_types <@ ARRAY['PRODUCT_PROVENANCE', 'COMMERCIAL_PERMIT', 'FACILITY_DOCUMENT', 'EQUIPMENT_DOCUMENT', 'PRODUCT_CERTIFICATION', 'PRODUCT_SAFETY'] AND evidence_types @> ARRAY['PRODUCT_PROVENANCE']
     ELSE
        evidence_types <@ ARRAY['TRADE_QUALIFICATION', 'WORK_EXPERIENCE', 'TRADE_REFERENCE', 'PORTFOLIO', 'TRADE_LICENCE', 'CREW_CREDENTIAL', 'TRADE_INSURANCE', 'TRADE_CERTIFICATION', 'TRADE_EQUIPMENT'] AND evidence_types @> ARRAY['TRADE_QUALIFICATION', 'WORK_EXPERIENCE']
     END
   )
 );

-- +goose Down
-- Prior validation refuses rollback when it would leave existing evidence unclassified.
ALTER TABLE provider_category_verification_cases
 DROP CONSTRAINT category_document_types,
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
