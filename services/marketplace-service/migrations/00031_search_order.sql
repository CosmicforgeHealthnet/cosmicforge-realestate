-- +goose Up
-- A search reads the first places of an order from an index instead of
-- weighing every match. Without words, the freshest statement comes first; a
-- picture and complete charges each count like a week.
ALTER TABLE market_properties ADD COLUMN fullness double precision NOT NULL DEFAULT 0;
-- +goose StatementBegin
CREATE FUNCTION market_properties_fullness() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    NEW.fullness := coalesce(date_part('epoch',greatest(NEW.confirmed_at,NEW.published_at)),0)/86400
        + CASE WHEN NEW.cover_media_id IS NULL THEN 0 ELSE 7 END + CASE WHEN NEW.charges_unknown THEN 0 ELSE 7 END;
    RETURN NEW;
END;
$fn$;
-- +goose StatementEnd
CREATE TRIGGER market_properties_fullness BEFORE INSERT OR UPDATE ON market_properties FOR EACH ROW EXECUTE FUNCTION market_properties_fullness();
UPDATE market_properties SET fullness=0;
CREATE INDEX market_properties_fullest ON market_properties (fullness DESC, id DESC) WHERE state='LIVE';
CREATE INDEX market_properties_fullest_journey ON market_properties (journey, fullness DESC, id DESC) WHERE state='LIVE';
CREATE INDEX market_properties_fullest_city ON market_properties (journey, lower(city), fullness DESC, id DESC) WHERE state='LIVE';
CREATE INDEX market_properties_cheapest ON market_properties (journey, currency, (coalesce(price_minor,9e15::float8)), id DESC) WHERE state='LIVE';
CREATE INDEX market_properties_least_upfront ON market_properties (journey, currency, (coalesce(upfront_minor,9e15::float8)), id DESC) WHERE state='LIVE';

-- +goose Down
DROP INDEX market_properties_least_upfront;
DROP INDEX market_properties_cheapest;
DROP INDEX market_properties_fullest_city;
DROP INDEX market_properties_fullest_journey;
DROP INDEX market_properties_fullest;
DROP TRIGGER market_properties_fullness ON market_properties;
DROP FUNCTION market_properties_fullness();
ALTER TABLE market_properties DROP COLUMN fullness;
