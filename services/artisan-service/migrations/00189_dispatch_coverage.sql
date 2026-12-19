-- +goose Up
-- Coarse coverage centres use tenths of a degree. Never store a precise
-- residence or a mobile worker's location in the service directory.
ALTER TABLE artisan_dispatch_windows ADD COLUMN centre_lat_e1 smallint,
 ADD COLUMN centre_lon_e1 smallint, ADD COLUMN radius_km integer,
 ADD CONSTRAINT dispatch_area CHECK(
 (centre_lat_e1 IS NULL AND centre_lon_e1 IS NULL AND radius_km IS NULL) OR
 (state='AVAILABLE' AND centre_lat_e1 IS NOT NULL AND centre_lon_e1 IS NOT NULL AND radius_km IS NOT NULL
 AND centre_lat_e1 BETWEEN -900 AND 900 AND centre_lon_e1 BETWEEN -1800 AND 1800 AND radius_km BETWEEN 1 AND 500));
CREATE OR REPLACE VIEW artisan_dispatch_current AS
 SELECT DISTINCT ON(service_id) service_id,version,service_version,state,regions,starts_at,ends_at,centre_lat_e1,centre_lon_e1,radius_km
 FROM artisan_dispatch_windows ORDER BY service_id,version DESC;

-- +goose StatementBegin
CREATE FUNCTION artisan_area_metres(lat1 integer,lon1 integer,lat2 integer,lon2 integer)
RETURNS integer LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE AS $$
 SELECT round(12742000 * asin(sqrt(least(1.0,
   power(sin(radians((lat2-lat1)/20.0)),2) +
   cos(radians(lat1/10.0))*cos(radians(lat2/10.0))*power(sin(radians((lon2-lon1)/20.0)),2)
 ))))::integer
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_dispatch_windows WHERE radius_km IS NOT NULL) THEN
  RAISE EXCEPTION 'retain dispatch coverage history';
 END IF;
END $$;
-- +goose StatementEnd
DROP FUNCTION artisan_area_metres(integer,integer,integer,integer);
DROP VIEW artisan_dispatch_current;
ALTER TABLE artisan_dispatch_windows DROP COLUMN centre_lat_e1, DROP COLUMN centre_lon_e1, DROP COLUMN radius_km;
CREATE VIEW artisan_dispatch_current AS
 SELECT DISTINCT ON(service_id) service_id,version,service_version,state,regions,starts_at,ends_at
 FROM artisan_dispatch_windows ORDER BY service_id,version DESC;
