-- +goose Up
-- What a decision rests on, apart from who made it. A document that a member of
-- staff looked at is not a check by a provider, and neither is an answer from
-- the official register itself.
ALTER TABLE verification_cases ADD COLUMN decision_basis text
    CHECK (decision_basis IN ('DOCUMENT_REVIEW','PROVIDER_CHECK','AUTHORITATIVE_SOURCE','TEST_ADAPTER'));
ALTER TABLE verification_decisions
    ADD COLUMN decision_basis       text,
    ADD COLUMN consulted_source     text CHECK (char_length(consulted_source) BETWEEN 1 AND 120),
    ADD COLUMN consulted_reference  text CHECK (char_length(consulted_reference) BETWEEN 1 AND 120),
    ADD COLUMN consulted_on         date;
UPDATE verification_decisions SET decision_basis = CASE
    WHEN decision_source = 'MANUAL_REVIEW' THEN 'DOCUMENT_REVIEW'
    WHEN provider = 'sandbox-kyc' THEN 'TEST_ADAPTER'
    ELSE 'PROVIDER_CHECK' END;
UPDATE verification_cases c SET decision_basis = d.decision_basis FROM verification_decisions d WHERE d.verification_id = c.verification_id;
ALTER TABLE verification_decisions ALTER COLUMN decision_basis SET NOT NULL;
ALTER TABLE verification_decisions
    ADD CONSTRAINT verification_decisions_basis CHECK ((decision_source = 'MANUAL_REVIEW') = (decision_basis = 'DOCUMENT_REVIEW')
        AND decision_basis IN ('DOCUMENT_REVIEW','PROVIDER_CHECK','AUTHORITATIVE_SOURCE','TEST_ADAPTER')),
    ADD CONSTRAINT verification_decisions_consulted CHECK (num_nulls(consulted_source, consulted_reference, consulted_on) IN (0, 3)
        AND (consulted_source IS NULL OR decision_source = 'MANUAL_REVIEW'));
ALTER TABLE manual_reviews DROP CONSTRAINT manual_reviews_reason_check;
ALTER TABLE manual_reviews ADD CONSTRAINT manual_reviews_reason_check
    CHECK (reason IN ('PROVIDER_INCONCLUSIVE','PROVIDER_FAILURE','PROVIDER_REQUESTED','NO_AUTOMATED_CHECK'));

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM verification_decisions) THEN
        RAISE EXCEPTION 'decisions record what they rest on; retain the additive schema';
    END IF;
END
$$;
-- +goose StatementEnd
UPDATE manual_reviews SET reason = 'PROVIDER_INCONCLUSIVE' WHERE reason = 'NO_AUTOMATED_CHECK';
ALTER TABLE manual_reviews DROP CONSTRAINT manual_reviews_reason_check;
ALTER TABLE manual_reviews ADD CONSTRAINT manual_reviews_reason_check
    CHECK (reason IN ('PROVIDER_INCONCLUSIVE','PROVIDER_FAILURE','PROVIDER_REQUESTED'));
ALTER TABLE verification_decisions DROP COLUMN decision_basis, DROP COLUMN consulted_source, DROP COLUMN consulted_reference, DROP COLUMN consulted_on;
ALTER TABLE verification_cases DROP COLUMN decision_basis;
