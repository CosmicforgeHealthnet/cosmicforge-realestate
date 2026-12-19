-- +goose Up
CREATE TABLE artisan_field_device_blocks (
    workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
    actor_id uuid NOT NULL REFERENCES domain_accounts(id),
    device_id uuid NOT NULL,
    grant_id uuid NOT NULL REFERENCES artisan_field_grants(id),
    blocked_by uuid NOT NULL REFERENCES domain_accounts(id),
    reason text NOT NULL CHECK (reason IN ('LOST','STOLEN','RETIRED')),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (workspace_id,actor_id,device_id)
);
CREATE TRIGGER field_device_block_immutable BEFORE UPDATE OR DELETE ON artisan_field_device_blocks
    FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE INDEX artisan_actor_device_grants ON artisan_field_grants(actor_id,device_id) WHERE revoked_at IS NULL;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    LOCK TABLE artisan_field_device_blocks IN ACCESS EXCLUSIVE MODE;
    IF EXISTS (SELECT FROM artisan_field_device_blocks) THEN
        RAISE EXCEPTION 'Cannot remove revoked field devices';
    END IF;
END $$;
-- +goose StatementEnd
DROP INDEX artisan_actor_device_grants;
DROP TABLE artisan_field_device_blocks;
