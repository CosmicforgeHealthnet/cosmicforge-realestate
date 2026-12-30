-- +goose Up
-- Materials, equipment and trade work may serve a Marketplace customer's
-- approved project.
ALTER TABLE project_supply_requests DROP CONSTRAINT project_supply_requests_source_domain_check,
 ADD CONSTRAINT project_supply_requests_source_domain_check CHECK(source_domain IN ('individual-owner','business-operations','marketplace'));
ALTER TABLE project_equipment_hires DROP CONSTRAINT project_equipment_hires_source_domain_check,
 ADD CONSTRAINT project_equipment_hires_source_domain_check CHECK(source_domain IN ('individual-owner','business-operations','marketplace'));
ALTER TABLE project_earnings_authorities DROP CONSTRAINT project_earnings_authorities_source_domain_check,
 ADD CONSTRAINT project_earnings_authorities_source_domain_check CHECK(source_domain IN ('individual-owner','business-operations','marketplace'));
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM project_supply_requests WHERE source_domain='marketplace') OR EXISTS(SELECT FROM project_equipment_hires WHERE source_domain='marketplace') OR EXISTS(SELECT FROM project_earnings_authorities WHERE source_domain='marketplace') THEN RAISE EXCEPTION 'retain the work of customers'; END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE project_supply_requests DROP CONSTRAINT project_supply_requests_source_domain_check,
 ADD CONSTRAINT project_supply_requests_source_domain_check CHECK(source_domain IN ('individual-owner','business-operations'));
ALTER TABLE project_equipment_hires DROP CONSTRAINT project_equipment_hires_source_domain_check,
 ADD CONSTRAINT project_equipment_hires_source_domain_check CHECK(source_domain IN ('individual-owner','business-operations'));
ALTER TABLE project_earnings_authorities DROP CONSTRAINT project_earnings_authorities_source_domain_check,
 ADD CONSTRAINT project_earnings_authorities_source_domain_check CHECK(source_domain IN ('individual-owner','business-operations'));
