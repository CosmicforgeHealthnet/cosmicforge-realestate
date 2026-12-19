-- +goose Up
-- One buyer challenge for the original unstarted installation. It never
-- changes the goods order, active shipment or inspected return.
CREATE TABLE provider_installation_remedies (
 return_id uuid PRIMARY KEY,
 booking_id uuid NOT NULL UNIQUE REFERENCES artisan_service_bookings(id),
 request jsonb NOT NULL,
 facts jsonb NOT NULL,
 observation bigint NOT NULL DEFAULT 0,
 acknowledged_at timestamptz,
 reconcile_at timestamptz NOT NULL DEFAULT now(),
 state text NOT NULL DEFAULT 'PENDING_PAYMENT' CHECK(state IN ('PENDING_PAYMENT','FAILED','DECLINED','REFUNDED')),
 refunded_minor bigint NOT NULL DEFAULT 0,
 CHECK(return_id=(request->>'return_id')::uuid AND booking_id=(request->>'booking_id')::uuid),
 CHECK(refunded_minor BETWEEN 0 AND (request->>'amount_minor')::bigint),
 CHECK((state='REFUNDED')=(refunded_minor=(request->>'amount_minor')::bigint))
);
CREATE INDEX provider_installation_remedy_due ON provider_installation_remedies(reconcile_at);
CREATE TABLE provider_installation_remedy_history (
 return_id uuid NOT NULL REFERENCES provider_installation_remedies(return_id),
 observation bigint NOT NULL,
 result jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(return_id,observation)
);
CREATE TRIGGER provider_installation_remedy_history_immutable BEFORE UPDATE OR DELETE ON provider_installation_remedy_history
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
ALTER VIEW provider_open_commitments RENAME TO provider_before_installation_remedies;
CREATE VIEW provider_open_commitments AS
 SELECT * FROM provider_before_installation_remedies
 UNION ALL SELECT s.workspace_id,'ARTISAN','INSTALLATION_REFUND',r.return_id
 FROM provider_installation_remedies r JOIN artisan_service_bookings b ON b.id=r.booking_id
 JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_services s ON s.id=t.service_id
 WHERE r.state NOT IN ('REFUNDED','DECLINED');
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_installation_remedies) THEN RAISE EXCEPTION 'retain package financial reviews'; END IF;
END $$;
-- +goose StatementEnd
DROP VIEW provider_open_commitments;
ALTER VIEW provider_before_installation_remedies RENAME TO provider_open_commitments;
DROP TABLE provider_installation_remedy_history,provider_installation_remedies;
