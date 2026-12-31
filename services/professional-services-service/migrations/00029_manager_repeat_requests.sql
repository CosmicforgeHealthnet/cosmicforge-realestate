-- +goose Up
-- A management mandate outlives a declined, expired or withdrawn enquiry.
-- Preserve the original mandate reference on each historical request.
-- All other sources keep the original uniqueness rule, including closed work.
CREATE UNIQUE INDEX service_requests_current_origin ON service_requests
    (workspace_id,party_domain,origin_type,origin_id)
    WHERE NOT (party_domain='property-manager' AND origin_type='MANAGEMENT_MANDATE'
               AND party_org=origin_id AND party_org IS NOT NULL
               AND state IN ('DECLINED','WITHDRAWN','EXPIRED'));
-- The generated name of the four-column constraint can be truncated by PostgreSQL.
-- +goose StatementBegin
DO $$
DECLARE old_key name;
BEGIN
    SELECT conname INTO STRICT old_key FROM pg_constraint
    WHERE conrelid='service_requests'::regclass AND contype='u'
      AND pg_get_constraintdef(oid)='UNIQUE (workspace_id, party_domain, origin_type, origin_id)';
    EXECUTE format('ALTER TABLE service_requests DROP CONSTRAINT %I',old_key);
END $$;
-- +goose StatementEnd

-- +goose Down
-- Refuse rollback if it would require destroying legitimate history.
ALTER TABLE service_requests ADD CONSTRAINT service_requests_original_origin
    UNIQUE (workspace_id,party_domain,origin_type,origin_id);
DROP INDEX service_requests_current_origin;
