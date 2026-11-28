-- +goose Up
-- PM-03 public profile, service packages and price books (spec §§4-7).
--
-- A profile belongs to an independent manager account or to a firm. Package
-- and price-book versions are immutable once published: a price change is a
-- new version for new quotes and never touches accepted agreements. Only
-- public-safe fields are snapshotted for discovery.

CREATE TABLE manager_profiles (
    id                     uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    owner_type             text        NOT NULL CHECK (owner_type IN ('ACCOUNT','FIRM')),
    owner_id               uuid        NOT NULL,
    state                  text        NOT NULL DEFAULT 'DRAFT' CHECK (state IN ('DRAFT','REVIEW','PUBLISHED','PAUSED','RESTRICTED')),
    display_name           text        NOT NULL CHECK (length(display_name) BETWEEN 2 AND 120),
    bio                    text        NOT NULL DEFAULT '' CHECK (length(bio) <= 2000),
    logo_media_id          uuid,
    years_experience       integer     NOT NULL DEFAULT 0 CHECK (years_experience BETWEEN 0 AND 80),
    languages              text[]      NOT NULL DEFAULT '{}',
    specialisations        text[]      NOT NULL DEFAULT '{}',
    emergency_coverage     boolean     NOT NULL DEFAULT false,
    emergency_hours        text        NOT NULL DEFAULT '' CHECK (length(emergency_hours) <= 200),
    published_version_id   uuid,
    restricted_reason      text,
    published_at           timestamptz,
    version                bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    UNIQUE (owner_type, owner_id)
);
CREATE INDEX manager_profiles_published_idx ON manager_profiles (published_at DESC, id DESC) WHERE state = 'PUBLISHED';

-- Immutable public-safe snapshot per publication.
CREATE TABLE profile_versions (
    id            uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    profile_id    uuid        NOT NULL REFERENCES manager_profiles(id),
    number        integer     NOT NULL CHECK (number > 0),
    snapshot      jsonb       NOT NULL,
    published_by  uuid        NOT NULL REFERENCES domain_accounts(id),
    published_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (profile_id, number)
);
ALTER TABLE manager_profiles ADD CONSTRAINT manager_profiles_published_version_fk FOREIGN KEY (published_version_id) REFERENCES profile_versions(id);

CREATE TABLE profile_service_areas (
    id           uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    profile_id   uuid        NOT NULL REFERENCES manager_profiles(id),
    region_code  text        NOT NULL CHECK (region_code ~ '^[A-Z]{2}(-[A-Z0-9]{1,3})?$'),
    city         text        NOT NULL DEFAULT '' CHECK (length(city) <= 120),
    active       boolean     NOT NULL DEFAULT true,
    version      bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX profile_service_areas_uniq ON profile_service_areas (profile_id, region_code, lower(city)) WHERE active;

CREATE TABLE service_packages (
    id                  uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    profile_id          uuid        NOT NULL REFERENCES manager_profiles(id),
    key                 text        NOT NULL CHECK (key ~ '^[A-Z][A-Z0-9_]{1,63}$'),
    state               text        NOT NULL DEFAULT 'DRAFT' CHECK (state IN ('DRAFT','PUBLISHED','RETIRED')),
    current_version_id  uuid,
    version             bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    UNIQUE (profile_id, key)
);

CREATE TABLE package_versions (
    id                 uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    package_id         uuid        NOT NULL REFERENCES service_packages(id),
    number             integer     NOT NULL CHECK (number > 0),
    name               text        NOT NULL CHECK (length(name) BETWEEN 2 AND 120),
    description        text        NOT NULL DEFAULT '' CHECK (length(description) <= 4000),
    service_code       text        NOT NULL CHECK (service_code IN ('LONG_LET_MANAGEMENT','SHORT_LET_MANAGEMENT','COMMERCIAL_MANAGEMENT','LAND_MANAGEMENT','HOSPITALITY_OPERATIONS','INSPECTION')),
    property_category  text        NOT NULL CHECK (property_category IN ('RESIDENTIAL','COMMERCIAL','LAND','HOSPITALITY','MIXED')),
    inclusions         text[]      NOT NULL DEFAULT '{}',
    exclusions         text[]      NOT NULL DEFAULT '{}',
    terms              text        NOT NULL DEFAULT '' CHECK (length(terms) <= 8000),
    state              text        NOT NULL DEFAULT 'DRAFT' CHECK (state IN ('DRAFT','PUBLISHED','RETIRED')),
    published_at       timestamptz,
    created_by         uuid        NOT NULL REFERENCES domain_accounts(id),
    created_at         timestamptz NOT NULL DEFAULT now(),
    UNIQUE (package_id, number)
);
CREATE UNIQUE INDEX package_versions_one_published ON package_versions (package_id) WHERE state = 'PUBLISHED';
ALTER TABLE service_packages ADD CONSTRAINT service_packages_current_version_fk FOREIGN KEY (current_version_id) REFERENCES package_versions(id);

-- A price book prices one package in one region and currency.
CREATE TABLE price_books (
    id           uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    package_id   uuid        NOT NULL REFERENCES service_packages(id),
    region_code  text        NOT NULL CHECK (region_code ~ '^[A-Z]{2}(-[A-Z0-9]{1,3})?$'),
    currency     text        NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    state        text        NOT NULL DEFAULT 'DRAFT' CHECK (state IN ('DRAFT','PUBLISHED','RETIRED')),
    version      bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX price_books_live_uniq ON price_books (package_id, region_code, currency) WHERE state <> 'RETIRED';

CREATE TABLE price_book_versions (
    id                uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    price_book_id     uuid        NOT NULL REFERENCES price_books(id),
    number            integer     NOT NULL CHECK (number > 0),
    rule              jsonb       NOT NULL,
    addons            jsonb       NOT NULL DEFAULT '[]'::jsonb,
    tax               jsonb,
    from_price_minor  bigint      CHECK (from_price_minor IS NULL OR from_price_minor >= 0),
    effective_from    timestamptz NOT NULL,
    effective_to      timestamptz,
    state             text        NOT NULL DEFAULT 'DRAFT' CHECK (state IN ('DRAFT','PUBLISHED','RETIRED')),
    published_at      timestamptz,
    created_by        uuid        NOT NULL REFERENCES domain_accounts(id),
    created_at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (price_book_id, number),
    CHECK (effective_to IS NULL OR effective_to > effective_from)
);
CREATE UNIQUE INDEX price_book_versions_one_published ON price_book_versions (price_book_id) WHERE state = 'PUBLISHED';

-- +goose StatementBegin
-- Published versions are immutable; only the move to RETIRED is allowed.
CREATE FUNCTION published_version_guard() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    IF TG_OP='DELETE' THEN RAISE EXCEPTION '% versions are retained', TG_TABLE_NAME USING ERRCODE='23514'; END IF;
    IF OLD.state IN ('PUBLISHED','RETIRED') THEN
        IF NEW.state='RETIRED' AND OLD.state='PUBLISHED' AND (to_jsonb(NEW) - 'state') = (to_jsonb(OLD) - 'state') THEN
            RETURN NEW;
        END IF;
        RAISE EXCEPTION 'published % are immutable', TG_TABLE_NAME USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END;
$fn$;
-- +goose StatementEnd
CREATE TRIGGER package_versions_immutable BEFORE UPDATE OR DELETE ON package_versions FOR EACH ROW EXECUTE FUNCTION published_version_guard();
CREATE TRIGGER price_book_versions_immutable BEFORE UPDATE OR DELETE ON price_book_versions FOR EACH ROW EXECUTE FUNCTION published_version_guard();

-- +goose StatementBegin
CREATE FUNCTION profile_versions_immutable() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    RAISE EXCEPTION 'profile_versions are immutable';
END;
$fn$;
-- +goose StatementEnd
CREATE TRIGGER profile_versions_no_update BEFORE UPDATE OR DELETE ON profile_versions FOR EACH ROW EXECUTE FUNCTION profile_versions_immutable();

-- Append-only publication log.
CREATE TABLE publication_history (
    id           uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    profile_id   uuid        NOT NULL REFERENCES manager_profiles(id),
    entity       text        NOT NULL CHECK (entity IN ('PROFILE','PACKAGE','PRICE_BOOK')),
    entity_id    uuid        NOT NULL,
    version_id   uuid,
    action       text        NOT NULL CHECK (action ~ '^[A-Z][A-Z0-9_]{1,63}$'),
    reason       text,
    actor_id     uuid        REFERENCES domain_accounts(id),
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX publication_history_profile_idx ON publication_history (profile_id, created_at DESC);
-- +goose StatementBegin
CREATE FUNCTION publication_history_append_only() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    RAISE EXCEPTION 'publication_history is append-only';
END;
$fn$;
-- +goose StatementEnd
CREATE TRIGGER publication_history_no_update BEFORE UPDATE OR DELETE ON publication_history FOR EACH ROW EXECUTE FUNCTION publication_history_append_only();

-- +goose Down
DROP TABLE publication_history;
DROP FUNCTION publication_history_append_only();
DROP TRIGGER profile_versions_no_update ON profile_versions;
DROP FUNCTION profile_versions_immutable();
DROP TRIGGER price_book_versions_immutable ON price_book_versions;
DROP TRIGGER package_versions_immutable ON package_versions;
DROP FUNCTION published_version_guard();
DROP TABLE price_book_versions;
DROP TABLE price_books;
ALTER TABLE service_packages DROP CONSTRAINT service_packages_current_version_fk;
DROP TABLE package_versions;
DROP TABLE service_packages;
DROP TABLE profile_service_areas;
ALTER TABLE manager_profiles DROP CONSTRAINT manager_profiles_published_version_fk;
DROP TABLE profile_versions;
DROP TABLE manager_profiles;
