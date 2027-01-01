-- +goose Up
-- Places like one place: the nearest prices of the same city and type, of the
-- city and of the region, without reading every place of a large city.
CREATE INDEX market_properties_like_city ON market_properties (journey, deal, currency, lower(city), (coalesce(price_minor,0)), id) WHERE state='LIVE';
CREATE INDEX market_properties_like_type ON market_properties (journey, deal, currency, lower(city), property_type, (coalesce(price_minor,0)), id) WHERE state='LIVE';
CREATE INDEX market_properties_like_region ON market_properties (journey, deal, currency, lower(state_region), (coalesce(price_minor,0)), id) WHERE state='LIVE';

-- +goose Down
DROP INDEX market_properties_like_region;
DROP INDEX market_properties_like_type;
DROP INDEX market_properties_like_city;
