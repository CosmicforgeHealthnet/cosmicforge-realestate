-- +goose Up
-- Source expiry events identify the upstream verification, not the local
-- case. A common business proof can govern both roles and many categories.
CREATE INDEX provider_review_legal_verification ON provider_eligibility_reviews(legal_verification_id);
CREATE INDEX provider_review_category_verification ON provider_eligibility_reviews(category_verification_id);

-- A late decision must never extend an approval after a representative
-- change or renewal retired either of its proofs. Use a non-blocking share lock so simultaneous
-- replacement and approval cannot deadlock. A busy proof requires retry.
-- +goose StatementBegin
CREATE FUNCTION provider_retired_review_cutoff() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.expires_at <= clock_timestamp() THEN RETURN NEW; END IF;
 PERFORM 1 FROM provider_workspace_verification_cases l
 WHERE l.id=NEW.legal_case_id AND l.verification_id=NEW.legal_verification_id
 AND l.superseded_by IS NULL FOR SHARE NOWAIT;
 IF NOT FOUND THEN
   NEW.expires_at:=clock_timestamp();
   RETURN NEW;
 END IF;
 PERFORM 1 FROM provider_category_verification_cases c
 WHERE c.id=NEW.category_case_id AND c.verification_id=NEW.category_verification_id
 AND c.superseded_by IS NULL FOR SHARE NOWAIT;
 IF NOT FOUND THEN NEW.expires_at:=clock_timestamp(); END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER provider_review_current BEFORE INSERT OR UPDATE OF expires_at,legal_case_id,category_case_id,legal_verification_id,category_verification_id
 ON provider_eligibility_reviews FOR EACH ROW EXECUTE FUNCTION provider_retired_review_cutoff();
-- +goose Down
DROP TRIGGER provider_review_current ON provider_eligibility_reviews;
DROP FUNCTION provider_retired_review_cutoff();
DROP INDEX provider_review_category_verification;
DROP INDEX provider_review_legal_verification;
