-- +goose Up
-- Property manager discovery projection: public-safe fields of published
-- manager profiles and their live offers, projected from
-- property_manager.profile.* and property_manager.catalogue.* events.
-- property-manager-service stays the authority for profiles, prices and
-- capacity; Marketplace never authors them, and the detail view reads the
-- manager back live from the service before showing prices.

CREATE TABLE manager_directory (
    profile_id          uuid PRIMARY KEY,
    profile_version_id  uuid        NOT NULL,
    owner_type          text        NOT NULL CHECK (owner_type IN ('ACCOUNT','FIRM')),
    display_name        text        NOT NULL,
    languages           text[]      NOT NULL DEFAULT '{}',
    specialisations     text[]      NOT NULL DEFAULT '{}',
    region_codes        text[]      NOT NULL DEFAULT '{}',
    emergency_coverage  boolean     NOT NULL DEFAULT false,
    badges              text[]      NOT NULL DEFAULT '{}',
    listed              boolean     NOT NULL,
    last_occurred_at    timestamptz NOT NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX manager_directory_listed_idx ON manager_directory (updated_at DESC) WHERE listed;

CREATE TABLE manager_offers (
    price_book_id          uuid PRIMARY KEY,
    profile_id             uuid        NOT NULL,
    package_id             uuid        NOT NULL,
    price_book_version_id  uuid,
    service_code           text        NOT NULL DEFAULT '',
    property_category      text        NOT NULL DEFAULT '',
    region_code            text        NOT NULL DEFAULT '',
    currency               text        NOT NULL DEFAULT '',
    model                  text        NOT NULL DEFAULT '',
    interval               text        NOT NULL DEFAULT '',
    from_price_minor       bigint,
    live                   boolean     NOT NULL,
    last_occurred_at       timestamptz NOT NULL,
    updated_at             timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX manager_offers_profile_idx ON manager_offers (profile_id) WHERE live;

-- +goose Down
DROP TABLE manager_offers;
DROP TABLE manager_directory;
