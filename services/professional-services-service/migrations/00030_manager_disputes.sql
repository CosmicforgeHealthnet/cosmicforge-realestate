-- +goose Up
-- Existing holds remain under the control of the original principal.
ALTER TABLE charges ADD COLUMN disputed_by_manager boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE charges DROP COLUMN disputed_by_manager;
