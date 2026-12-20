-- +goose Up
ALTER TABLE property_supply_orders ADD CONSTRAINT handover_only_for_replacement
 CHECK (NOT (projection ? 'handover') OR
  (projection->>'direct'='false'
   AND projection->'handover'->>'assignment_id' <> grant_data->>'assignment_id'
   AND projection->'handover'->>'manager_id' <> grant_data->>'manager_id') IS TRUE);
CREATE INDEX property_supply_handover ON property_supply_orders
 (principal_id,property_id,((projection->'handover')->>'assignment_id'),id DESC)
 WHERE projection ? 'handover';

-- +goose Down
DROP INDEX property_supply_handover;
ALTER TABLE property_supply_orders DROP CONSTRAINT handover_only_for_replacement;
