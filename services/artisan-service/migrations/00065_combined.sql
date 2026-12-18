-- +goose Up
-- Package revisions are immutable. Updating a published offer creates a
-- new package ID and links it to the previous version.
CREATE TABLE provider_mixed_packages(
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 product_id uuid NOT NULL REFERENCES vendor_products(id),
 service_id uuid NOT NULL REFERENCES artisan_services(id),
 created_by uuid NOT NULL,
 previous_id uuid UNIQUE REFERENCES provider_mixed_packages(id),
 version bigint NOT NULL CHECK(version>0),
 snapshot jsonb NOT NULL,
 published_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(workspace_id,created_by) REFERENCES provider_workspace_memberships(workspace_id,account_id)
);
CREATE INDEX provider_packages_owner ON provider_mixed_packages(workspace_id,id DESC);
CREATE INDEX provider_packages_published ON provider_mixed_packages(id DESC) WHERE published_at IS NOT NULL;
CREATE TABLE provider_mixed_checkouts(
 quote_id uuid PRIMARY KEY REFERENCES vendor_commerce_quotes(id),
 package_id uuid NOT NULL REFERENCES provider_mixed_packages(id),
 service_scope jsonb NOT NULL,
 booking_id uuid UNIQUE REFERENCES artisan_service_bookings(id),
 hold_id uuid UNIQUE REFERENCES vendor_checkout_holds(id),
 order_id uuid UNIQUE REFERENCES vendor_seller_orders(id),
 labour_minor bigint NOT NULL CHECK(labour_minor>0),
 labour_tax_minor bigint CHECK(labour_tax_minor BETWEEN 0 AND labour_minor),
 labour_fee_minor bigint CHECK(labour_fee_minor>=0 AND labour_fee_minor<labour_minor),
 wallet_ref uuid,
 attestation_ref uuid,
 CHECK((booking_id IS NULL)=(hold_id IS NULL)),
 CHECK(order_id IS NULL OR booking_id IS NOT NULL AND labour_tax_minor IS NOT NULL AND labour_fee_minor IS NOT NULL),
 CHECK((wallet_ref IS NULL)=(attestation_ref IS NULL))
);
CREATE INDEX provider_mixed_packages_usage ON provider_mixed_checkouts(package_id);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_mixed_packages) THEN RAISE EXCEPTION 'retain mixed package history'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE provider_mixed_checkouts,provider_mixed_packages;
