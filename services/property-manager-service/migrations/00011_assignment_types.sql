-- +goose Up
-- PM-05 assignment types on staff scope grants (spec §8): PRIMARY (one per
-- mandate and capability), BACKUP, TEMPORARY (time-limited), INSPECTION_ONLY,
-- VIEWING_ONLY and EMERGENCY (time-limited, with a reason). Existing grants
-- are PRIMARY.
ALTER TABLE staff_scope_grants
    ADD COLUMN assignment_type text NOT NULL DEFAULT 'PRIMARY'
        CHECK (assignment_type IN ('PRIMARY','BACKUP','TEMPORARY','INSPECTION_ONLY','VIEWING_ONLY','EMERGENCY')),
    ADD COLUMN reason text CHECK (reason IS NULL OR length(reason) BETWEEN 3 AND 500),
    ADD COLUMN ended_reason text;
ALTER TABLE staff_scope_grants ADD CONSTRAINT staff_scope_grants_time_limited_check
    CHECK (assignment_type NOT IN ('TEMPORARY','EMERGENCY') OR effective_to IS NOT NULL);
ALTER TABLE staff_scope_grants ADD CONSTRAINT staff_scope_grants_emergency_reason_check
    CHECK (assignment_type <> 'EMERGENCY' OR reason IS NOT NULL);
CREATE INDEX staff_scope_grants_mandate_idx ON staff_scope_grants (mandate_source, mandate_id) WHERE state = 'ACTIVE';

-- +goose Down
DROP INDEX staff_scope_grants_mandate_idx;
ALTER TABLE staff_scope_grants DROP CONSTRAINT staff_scope_grants_emergency_reason_check;
ALTER TABLE staff_scope_grants DROP CONSTRAINT staff_scope_grants_time_limited_check;
ALTER TABLE staff_scope_grants DROP COLUMN ended_reason, DROP COLUMN reason, DROP COLUMN assignment_type;
