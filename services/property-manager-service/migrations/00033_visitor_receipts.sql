-- +goose Up
-- Older deployments could keep one-time visitor codes after check-in.
-- Only pending deliveries can still need that secret for a signed retry.
UPDATE delegated_commands
   SET payload = payload - 'access_code'
 WHERE action = 'VIEWING_ATTEND' AND payload ? 'access_code'
   AND state IN ('COMMITTED','DENIED','CONFLICT');

UPDATE delegated_commands
   SET result = result - 'access_code'
 WHERE action LIKE 'VIEWING\_%' ESCAPE '\' AND result ? 'access_code';

-- Ask the worker to seal legacy pending codes before reading back.
UPDATE delegated_commands
   SET next_readback_at = now()
 WHERE action = 'VIEWING_ATTEND' AND payload ? 'access_code'
   AND NOT (payload ? 'visitor_key_id')
   AND state IN ('SENT','UNKNOWN_PENDING_READBACK');

-- +goose Down
-- A rollback must not reconstruct one-time credentials.
SELECT 1;
