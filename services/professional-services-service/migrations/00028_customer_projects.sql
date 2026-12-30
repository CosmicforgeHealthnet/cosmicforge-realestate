-- +goose Up
-- A Marketplace customer may commission building work on a place whose right
-- to build Property Operations confirmed.
ALTER TABLE professional_supply_contracts DROP CONSTRAINT professional_supply_contracts_source_domain_check,
 ADD CONSTRAINT professional_supply_contracts_source_domain_check CHECK(source_domain IN ('individual-owner','business-operations','marketplace'));
ALTER TABLE professional_construction_tenders DROP CONSTRAINT professional_construction_tenders_source_domain_check,
 ADD CONSTRAINT professional_construction_tenders_source_domain_check CHECK(source_domain IN ('individual-owner','business-operations','marketplace'));
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM professional_supply_contracts WHERE source_domain='marketplace') OR EXISTS(SELECT FROM professional_construction_tenders WHERE source_domain='marketplace') THEN RAISE EXCEPTION 'retain the work of customers'; END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE professional_supply_contracts DROP CONSTRAINT professional_supply_contracts_source_domain_check,
 ADD CONSTRAINT professional_supply_contracts_source_domain_check CHECK(source_domain IN ('individual-owner','business-operations'));
ALTER TABLE professional_construction_tenders DROP CONSTRAINT professional_construction_tenders_source_domain_check,
 ADD CONSTRAINT professional_construction_tenders_source_domain_check CHECK(source_domain IN ('individual-owner','business-operations'));
