-- +goose Up
-- Store a short route only on the active admission challenge. A single
-- revocation path covers occupant withdrawal, assignment changes and safety.
ALTER TABLE artisan_visit_codes
 ADD COLUMN entry_directions text,
 ADD COLUMN contact_role text,
 ADD CONSTRAINT artisan_site_entry_pair CHECK(
 (entry_directions IS NULL AND contact_role IS NULL) OR
 (entry_directions IS NOT NULL AND octet_length(entry_directions) BETWEEN 3 AND 220
 AND contact_role IS NOT NULL AND contact_role IN ('SITE_OFFICE','FRONT_DESK','SECURITY_POST','DUTY_MANAGER')
 AND revoked_at IS NULL AND used_at IS NULL));
CREATE INDEX artisan_site_entry_expiry ON artisan_visit_codes(expires_at) WHERE entry_directions IS NOT NULL;

-- +goose StatementBegin
CREATE FUNCTION purge_site_entry() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.revoked_at IS NOT NULL OR NEW.used_at IS NOT NULL THEN
  NEW.entry_directions=NULL;
  NEW.contact_role=NULL;
 END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER artisan_site_entry_purge BEFORE UPDATE OF revoked_at, used_at ON artisan_visit_codes
 FOR EACH ROW EXECUTE FUNCTION purge_site_entry();

-- +goose Down
DROP TRIGGER artisan_site_entry_purge ON artisan_visit_codes;
DROP FUNCTION purge_site_entry();
DROP INDEX artisan_site_entry_expiry;
ALTER TABLE artisan_visit_codes DROP CONSTRAINT artisan_site_entry_pair,
 DROP COLUMN entry_directions, DROP COLUMN contact_role;
