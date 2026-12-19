-- +goose Up
-- An adverse source signal can shorten a review. A positive event alone
-- can never approve an application, extend eligibility, or restore access.
CREATE TABLE provider_evidence_signals (
 source_kind text NOT NULL CHECK(source_kind IN ('verification','media')),
 source_id uuid NOT NULL,
 event_id uuid NOT NULL UNIQUE,
 status text NOT NULL CHECK(status IN ('SCANNING','READY','VERIFIED','REJECTED','EXPIRED','DELETED')),
 precedence int NOT NULL,
 observed_at timestamptz NOT NULL,
 PRIMARY KEY(source_kind,source_id)
);
CREATE INDEX provider_legal_evidence_idx ON provider_workspace_verification_cases USING gin(evidence_media_ids);
CREATE INDEX provider_category_evidence_idx ON provider_category_verification_cases USING gin(evidence_media_ids);
CREATE INDEX provider_legal_review_idx ON provider_eligibility_reviews(legal_case_id);
-- +goose StatementBegin
CREATE FUNCTION provider_review_cutoff() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF EXISTS (
 SELECT FROM provider_category_verification_cases c,provider_workspace_verification_cases l,provider_evidence_signals s
 WHERE c.id=NEW.category_case_id AND l.id=NEW.legal_case_id AND s.precedence>=3
 AND ((s.source_kind='verification' AND s.source_id IN (NEW.legal_verification_id,NEW.category_verification_id))
 OR (s.source_kind='media' AND s.source_id=ANY(c.evidence_media_ids||l.evidence_media_ids)))) THEN
 NEW.expires_at:=least(NEW.expires_at,clock_timestamp());
 END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER provider_review_evidence BEFORE INSERT OR UPDATE OF expires_at,legal_verification_id,category_verification_id ON provider_eligibility_reviews
 FOR EACH ROW EXECUTE FUNCTION provider_review_cutoff();
-- +goose Down
DROP TRIGGER provider_review_evidence ON provider_eligibility_reviews;
DROP FUNCTION provider_review_cutoff();
DROP INDEX provider_legal_evidence_idx,provider_category_evidence_idx,provider_legal_review_idx;
DROP TABLE provider_evidence_signals;
