-- +goose Up
ALTER TABLE review_cases DROP CONSTRAINT review_cases_kind_check;
ALTER TABLE review_cases ADD CONSTRAINT review_cases_kind_check CHECK (kind IN
 ('DISPUTE','MODERATION','FINANCIAL_REMEDY','HIGH_RISK','APPEAL','MANAGER_COMPLAINT','FEE_DISPUTE','PAYOUT_APPROVAL','PRIVACY_REQUEST','PROVIDER_ELIGIBILITY','ORDER_DISPUTE','PROVIDER_REMEDIATION','PROPERTY_MATCH'));
ALTER TABLE review_cases ADD CONSTRAINT property_match_source CHECK (
 (kind='PROPERTY_MATCH')=(source_service='property-operations-service')
 AND (kind<>'PROPERTY_MATCH' OR (
   source_reference ~ '^property-match:[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$'
   AND title='Property match review' AND summary=''
   AND amount_minor IS NULL AND currency IS NULL AND subject_service IS NULL AND subject_account_id IS NULL
   AND organisation_id IS NULL AND business_record_id IS NULL AND business_version IS NULL
   AND coalesce(attributes->>'digest','') ~ '^[0-9a-f]{64}$'
   AND (proposed_outcome IS NULL OR proposed_outcome IN ('VERIFIED','REJECTED'))
   AND (outcome IS NULL OR (proposed_outcome IS NOT NULL AND outcome=proposed_outcome))
 )));

-- +goose StatementBegin
CREATE FUNCTION guard_property_match_basis() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF (OLD.kind='PROPERTY_MATCH' OR NEW.kind='PROPERTY_MATCH') AND
    (OLD.kind,OLD.source_service,OLD.source_reference,OLD.attributes)
    IS DISTINCT FROM (NEW.kind,NEW.source_service,NEW.source_reference,NEW.attributes) THEN
   RAISE EXCEPTION 'immutable property match evidence' USING ERRCODE='23514';
 END IF;
 RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER property_match_basis BEFORE UPDATE OF kind, source_service, source_reference, attributes ON review_cases
 FOR EACH ROW EXECUTE FUNCTION guard_property_match_basis();

-- +goose Down
-- Reinstating the old constraint refuses downgrade while any match case exists.
ALTER TABLE review_cases DROP CONSTRAINT review_cases_kind_check;
ALTER TABLE review_cases ADD CONSTRAINT review_cases_kind_check CHECK (kind IN
 ('DISPUTE','MODERATION','FINANCIAL_REMEDY','HIGH_RISK','APPEAL','MANAGER_COMPLAINT','FEE_DISPUTE','PAYOUT_APPROVAL','PRIVACY_REQUEST','PROVIDER_ELIGIBILITY','ORDER_DISPUTE','PROVIDER_REMEDIATION'));
DROP TRIGGER property_match_basis ON review_cases;
DROP FUNCTION guard_property_match_basis();
ALTER TABLE review_cases DROP CONSTRAINT property_match_source;
