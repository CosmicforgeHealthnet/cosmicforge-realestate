-- +goose Up
ALTER TABLE provider_staff
 DROP CONSTRAINT provider_staff_permissions_check,
 ADD CONSTRAINT provider_staff_permissions_check
 CHECK (cardinality(permissions) BETWEEN 1 AND 7
   AND permissions <@ ARRAY['VENDOR_CASHIER','VENDOR_WAREHOUSE','VENDOR_REPORTS','ARTISAN_FIELD','ARTISAN_REPORTS','COMBINED_REPORTS','VENDOR_PRICING']::text[]);
ALTER TABLE provider_staff_templates
 DROP CONSTRAINT provider_staff_templates_permissions_check,
 ADD CONSTRAINT provider_staff_templates_permissions_check
 CHECK (cardinality(permissions) BETWEEN 1 AND 7
   AND permissions <@ ARRAY['VENDOR_CASHIER','VENDOR_WAREHOUSE','VENDOR_REPORTS','ARTISAN_FIELD','ARTISAN_REPORTS','COMBINED_REPORTS','VENDOR_PRICING']::text[]);

-- +goose Down
-- A rollback must fail if it would invalidate a current or historical grant.
ALTER TABLE provider_staff
 DROP CONSTRAINT provider_staff_permissions_check,
 ADD CONSTRAINT provider_staff_permissions_check
 CHECK (cardinality(permissions) >0
   AND permissions <@ ARRAY['VENDOR_CASHIER','VENDOR_WAREHOUSE','VENDOR_REPORTS','ARTISAN_FIELD','ARTISAN_REPORTS','COMBINED_REPORTS']::text[]);
ALTER TABLE provider_staff_templates
 DROP CONSTRAINT provider_staff_templates_permissions_check,
 ADD CONSTRAINT provider_staff_templates_permissions_check
 CHECK (cardinality(permissions) BETWEEN 1 AND 6
   AND permissions <@ ARRAY['VENDOR_CASHIER','VENDOR_WAREHOUSE','VENDOR_REPORTS','ARTISAN_FIELD','ARTISAN_REPORTS','COMBINED_REPORTS']::text[]);
