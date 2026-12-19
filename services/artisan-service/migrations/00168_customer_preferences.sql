-- +goose Up
-- Explicit customer choices. Private customer keys remain only in the
-- original signed checkout evidence. No walk-in or external identifiers.
CREATE TABLE vendor_order_preferences (
 order_id uuid PRIMARY KEY REFERENCES vendor_seller_orders(id),
 relationship_ref uuid,
 version bigint NOT NULL CHECK(version>0),
 state text NOT NULL CHECK(state IN ('ACTIVE','REVOKED','EXPIRED')),
 channel text,
 expires_at timestamptz,
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK((state='ACTIVE' AND relationship_ref IS NOT NULL AND channel IS NOT NULL AND channel IN ('NONE','IN_APP') AND expires_at IS NOT NULL)
 OR (state<>'ACTIVE' AND relationship_ref IS NULL AND channel IS NULL AND expires_at IS NULL))
);
CREATE INDEX vendor_order_preferences_due ON vendor_order_preferences(expires_at,order_id) WHERE state='ACTIVE';
CREATE TABLE vendor_order_preference_history (
 order_id uuid NOT NULL REFERENCES vendor_order_preferences(order_id),
 version bigint NOT NULL,
 decision text NOT NULL CHECK(decision IN ('GRANT','REVOKE','EXPIRE')),
 channel text,
 expires_at timestamptz,
 linked boolean NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(order_id,version)
);
CREATE TRIGGER vendor_preference_immutable BEFORE UPDATE OR DELETE ON vendor_order_preference_history FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_order_preferences) THEN
 RAISE EXCEPTION 'retain buyer preference history';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_order_preference_history,vendor_order_preferences;
