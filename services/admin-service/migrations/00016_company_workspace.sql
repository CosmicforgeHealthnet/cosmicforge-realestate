-- +goose Up
ALTER TABLE review_cases DROP CONSTRAINT review_cases_kind_check;
ALTER TABLE review_cases ADD CONSTRAINT review_cases_kind_check CHECK (kind IN
 ('DISPUTE','MODERATION','FINANCIAL_REMEDY','HIGH_RISK','APPEAL','MANAGER_COMPLAINT','FEE_DISPUTE','PAYOUT_APPROVAL','PRIVACY_REQUEST','PROVIDER_ELIGIBILITY','ORDER_DISPUTE','PROVIDER_REMEDIATION','PROPERTY_MATCH','COMPANY_WORKSPACE'));
ALTER TABLE review_cases ADD CONSTRAINT company_workspace_source CHECK (
 kind<>'COMPANY_WORKSPACE' OR (
   source_service='business-operations-service'
   AND source_reference ~ '^company-workspace:[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$'
   AND title='Company workspace review' AND summary=''
   AND amount_minor IS NULL AND currency IS NULL AND subject_service IS NULL AND subject_account_id IS NULL
   AND organisation_id IS NOT NULL AND business_record_id IS NULL AND business_version IS NULL
   AND attributes ?& ARRAY['organisation_id','workspace_id','party_id','representative_account_id','membership_id','kyb_case_id','evidence_id','reason_code','source_version','digest']
   AND coalesce(attributes->>'organisation_id','')=organisation_id::text
   AND coalesce(attributes->>'reason_code','')='PROTECTIVE_REVIEW_REQUEST'
   AND coalesce(attributes->>'source_version','') ~ '^[1-9][0-9]*$'
   AND coalesce(attributes->>'digest','') ~ '^[0-9a-f]{64}$'
   AND (proposed_outcome IS NULL OR proposed_outcome IN ('SUPPORTED','DECLINED'))
   AND (outcome IS NULL OR (proposed_outcome IS NOT NULL AND outcome=proposed_outcome))
 ));

-- +goose StatementBegin
CREATE FUNCTION guard_company_workspace_basis() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF (OLD.kind='COMPANY_WORKSPACE' OR NEW.kind='COMPANY_WORKSPACE') AND
    (OLD.state='DECIDED' OR
     (OLD.kind,OLD.source_service,OLD.source_reference,OLD.organisation_id,OLD.attributes)
     IS DISTINCT FROM (NEW.kind,NEW.source_service,NEW.source_reference,NEW.organisation_id,NEW.attributes)) THEN
   RAISE EXCEPTION 'immutable company review basis or decision' USING ERRCODE='23514';
 END IF;
 RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER company_workspace_basis BEFORE UPDATE ON review_cases
 FOR EACH ROW EXECUTE FUNCTION guard_company_workspace_basis();

-- +goose Down
-- Preserve recorded reviews. A database with any such case cannot downgrade.
ALTER TABLE review_cases DROP CONSTRAINT review_cases_kind_check;
ALTER TABLE review_cases ADD CONSTRAINT review_cases_kind_check CHECK (kind IN
 ('DISPUTE','MODERATION','FINANCIAL_REMEDY','HIGH_RISK','APPEAL','MANAGER_COMPLAINT','FEE_DISPUTE','PAYOUT_APPROVAL','PRIVACY_REQUEST','PROVIDER_ELIGIBILITY','ORDER_DISPUTE','PROVIDER_REMEDIATION','PROPERTY_MATCH'));
DROP TRIGGER company_workspace_basis ON review_cases;
DROP FUNCTION guard_company_workspace_basis();
ALTER TABLE review_cases DROP CONSTRAINT company_workspace_source;
