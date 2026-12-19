-- +goose Up
-- These are read invalidations only. Each family occupies one row even
-- when the source has many tenants. No payload, actor or order reference.
CREATE TABLE customer_source_watermarks(
 family text PRIMARY KEY CHECK(family IN ('products','stock','services','slots','packages','jobs','bookings','rentals','orders','product_warranties','service_warranties','returns')),
 generation bigint NOT NULL CHECK(generation>0),
 source_time timestamptz NOT NULL
);
-- +goose Down
DROP TABLE customer_source_watermarks;
