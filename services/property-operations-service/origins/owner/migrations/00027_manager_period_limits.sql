-- +goose Up
-- PM-05 cumulative spend caps (property-manager spec §8): besides the
-- per-job limit, an owner may cap what a manager approves per calendar
-- month on a permission version. NULL keeps today's per-job limits only.
ALTER TABLE manager_permissions ADD COLUMN period_limit_minor bigint CHECK (period_limit_minor IS NULL OR period_limit_minor >= 0);

-- +goose Down
ALTER TABLE manager_permissions DROP COLUMN period_limit_minor;
