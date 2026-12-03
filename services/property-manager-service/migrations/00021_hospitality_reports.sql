-- +goose Up
-- S13-03: a hospitality report carries the source's KPIs, labelled.
ALTER TABLE manager_reports DROP CONSTRAINT manager_reports_kind_check;
ALTER TABLE manager_reports ADD CONSTRAINT manager_reports_kind_check CHECK (kind IN ('DAILY','WEEKLY','MONTHLY','INCIDENT','INSPECTION','MAINTENANCE','BOOKING','FINANCIAL','END_OF_ASSIGNMENT','HOSPITALITY'));

-- +goose Down
ALTER TABLE manager_reports DROP CONSTRAINT manager_reports_kind_check;
ALTER TABLE manager_reports ADD CONSTRAINT manager_reports_kind_check CHECK (kind IN ('DAILY','WEEKLY','MONTHLY','INCIDENT','INSPECTION','MAINTENANCE','BOOKING','FINANCIAL','END_OF_ASSIGNMENT'));
