-- +goose Up
-- Owner listings: a minimal projection of Individual Owner listings
-- (listing.published/updated/paused/withdrawn.v1) so customers can report a
-- live owner listing. The owner service stays the authority for the
-- listing; reports are delivered to it as marketplace.listing.reported.v1
-- and it decides what a report means (freshness check or review).

CREATE TABLE owner_listings (
    listing_id        uuid PRIMARY KEY,
    property_id       uuid        NOT NULL,
    title             text        NOT NULL DEFAULT '',
    status            text        NOT NULL CHECK (status IN ('DRAFT','READY_FOR_REVIEW','PUBLISHED','PAUSED','WITHDRAWN','ARCHIVED')),
    version_no        integer     NOT NULL CHECK (version_no >= 0),
    last_occurred_at  timestamptz NOT NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now()
);
-- +goose StatementBegin
CREATE FUNCTION owner_listings_guard() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    IF TG_OP='DELETE' THEN RAISE EXCEPTION 'owner_listings are retained' USING ERRCODE='23514'; END IF;
    IF NEW.version_no < OLD.version_no OR NEW.last_occurred_at < OLD.last_occurred_at THEN
        RAISE EXCEPTION 'owner listing projection cannot move backwards' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END;
$fn$;
-- +goose StatementEnd
CREATE TRIGGER owner_listings_guard BEFORE UPDATE OR DELETE ON owner_listings FOR EACH ROW EXECUTE FUNCTION owner_listings_guard();

CREATE TABLE owner_listing_reports (
    id                    uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    listing_id            uuid        NOT NULL REFERENCES owner_listings(listing_id),
    customer_account_id   uuid        NOT NULL REFERENCES domain_accounts(id),
    report_type           text        NOT NULL CHECK (report_type IN ('STALE','UNAVAILABLE','DUPLICATE','MISLEADING','PRICE_MISMATCH','FRAUD_SUSPECTED')),
    created_at            timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX owner_listing_reports_dedupe ON owner_listing_reports (customer_account_id, listing_id, report_type, created_at DESC);
-- +goose StatementBegin
CREATE FUNCTION owner_listing_reports_append_only() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    RAISE EXCEPTION 'owner_listing_reports is append-only' USING ERRCODE='23514';
END;
$fn$;
-- +goose StatementEnd
CREATE TRIGGER owner_listing_reports_immutable BEFORE UPDATE OR DELETE ON owner_listing_reports FOR EACH ROW EXECUTE FUNCTION owner_listing_reports_append_only();

-- +goose Down
SELECT 1;
