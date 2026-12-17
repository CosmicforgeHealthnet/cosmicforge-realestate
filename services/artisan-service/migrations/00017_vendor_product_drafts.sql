-- +goose Up
CREATE TABLE vendor_products (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
    category_type_id uuid NOT NULL CHECK (substring(category_type_id::text,15,1)='5'),
    state text NOT NULL CHECK (state IN ('DRAFT','ARCHIVED')),
    version bigint NOT NULL CHECK (version>0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (workspace_id,id)
);
CREATE INDEX vendor_product_workspace ON vendor_products(workspace_id,updated_at DESC,id);

CREATE TABLE vendor_product_versions (
    product_id uuid NOT NULL REFERENCES vendor_products(id),
    version bigint NOT NULL,
    schema_version integer NOT NULL CHECK (schema_version>0),
    schema_snapshot jsonb NOT NULL,
    payload jsonb NOT NULL CHECK (jsonb_typeof(payload)='object'),
    created_by uuid NOT NULL REFERENCES domain_accounts(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (product_id,version)
);
ALTER TABLE vendor_products ADD CONSTRAINT vendor_current_product_version
    FOREIGN KEY (id,version) REFERENCES vendor_product_versions(product_id,version) DEFERRABLE INITIALLY DEFERRED;

CREATE TABLE vendor_product_skus (
    workspace_id uuid NOT NULL,
    product_id uuid NOT NULL,
    sku text NOT NULL CHECK (sku=upper(sku) AND length(sku) BETWEEN 1 AND 64),
    variant_id uuid NOT NULL UNIQUE,
    PRIMARY KEY (workspace_id,sku),
    FOREIGN KEY (workspace_id,product_id) REFERENCES vendor_products(workspace_id,id)
);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM vendor_products) THEN
        RAISE EXCEPTION 'vendor product history exists; retain the additive schema';
    END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_product_skus,vendor_product_versions,vendor_products;
