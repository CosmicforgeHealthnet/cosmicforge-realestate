-- +goose Up
CREATE TABLE vendor_price_books (
    id uuid PRIMARY KEY,
    product_id uuid NOT NULL,
    product_version bigint NOT NULL,
    sku_id uuid NOT NULL REFERENCES vendor_product_skus(variant_id),
    version bigint NOT NULL CHECK (version>0),
    currency text NOT NULL CHECK (currency='NGN'),
    mode text NOT NULL CHECK(mode IN ('ALL_UNITS','MARGINAL')),
    tiers jsonb NOT NULL CHECK (jsonb_typeof(tiers)='array' AND jsonb_array_length(tiers)>0),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(sku_id,version),
    FOREIGN KEY(product_id,product_version) REFERENCES vendor_product_versions(product_id,version)
);
CREATE TABLE vendor_price_previews (
    id uuid PRIMARY KEY,
    price_book_id uuid NOT NULL REFERENCES vendor_price_books(id),
    created_by uuid NOT NULL REFERENCES domain_accounts(id),
    snapshot jsonb NOT NULL,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM vendor_price_books) THEN
        RAISE EXCEPTION 'vendor pricing history exists; retain the additive schema';
    END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_price_previews,vendor_price_books;
