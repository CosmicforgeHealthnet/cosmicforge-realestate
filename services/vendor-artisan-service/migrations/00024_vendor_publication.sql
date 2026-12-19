-- +goose Up
ALTER TABLE vendor_products DROP CONSTRAINT vendor_products_state_check;
ALTER TABLE vendor_products ADD CONSTRAINT vendor_products_state_check
 CHECK(state IN ('DRAFT','UNDER_REVIEW','PUBLISHED','PAUSED','REJECTED','ARCHIVED'));

CREATE TABLE vendor_publication_reviews (
 product_id uuid NOT NULL,
 version bigint NOT NULL,
 policy_id uuid NOT NULL REFERENCES provider_publication_policies(id),
 category_case_id uuid NOT NULL REFERENCES provider_eligibility_reviews(category_case_id),
 admin_case_id uuid NOT NULL UNIQUE,
 digest text NOT NULL CHECK(length(digest)=64),
 decision text NOT NULL DEFAULT 'UNDER_REVIEW' CHECK(decision IN ('UNDER_REVIEW','KEEP','REMOVE')),
 submitted_at timestamptz NOT NULL DEFAULT now(),
 decided_at timestamptz,
 PRIMARY KEY(product_id,version),
 FOREIGN KEY(product_id,version) REFERENCES vendor_product_versions(product_id,version)
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT 1 FROM vendor_publication_reviews) THEN
  RAISE EXCEPTION 'retain product moderation history';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_publication_reviews;
ALTER TABLE vendor_products DROP CONSTRAINT vendor_products_state_check;
ALTER TABLE vendor_products ADD CONSTRAINT vendor_products_state_check CHECK(state IN ('DRAFT','ARCHIVED'));
