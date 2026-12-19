-- +goose Up
CREATE TABLE provider_eligibility_reviews (
    category_case_id uuid PRIMARY KEY REFERENCES provider_category_verification_cases(id),
    legal_case_id uuid NOT NULL REFERENCES provider_workspace_verification_cases(id),
    admin_case_id uuid NOT NULL UNIQUE,
    legal_verification_id uuid NOT NULL REFERENCES provider_workspace_verification_cases(verification_id),
    category_verification_id uuid NOT NULL REFERENCES provider_category_verification_cases(verification_id),
    state text NOT NULL CHECK (state IN ('UNDER_REVIEW','APPROVED','REJECTED')),
    admin_version bigint NOT NULL CHECK (admin_version > 0),
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM provider_eligibility_reviews) THEN
        RAISE EXCEPTION 'eligibility decisions have been recorded; retain the additive schema';
    END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE provider_eligibility_reviews;
