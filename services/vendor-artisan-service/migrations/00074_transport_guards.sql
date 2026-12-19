-- +goose Up
ALTER TABLE vendor_transport_jobs ADD CONSTRAINT transport_binding CHECK (
 version > 0 AND remote_version >= 0
 AND terms ?& ARRAY['id','shipment_id','mode']
 AND terms->>'id'=id::text AND terms->>'shipment_id'=shipment_id::text
 AND terms->>'mode' IN ('KARRYAM','VENDOR')
 AND (state IN ('QUOTING','CANCELLED') OR (quote_expiry IS NOT NULL AND fee_minor IS NOT NULL))
 AND (state='DELIVERED' OR proof_ref IS NULL)
 AND (terms->>'mode'<>'KARRYAM' OR state NOT IN ('BOOKED','DISPATCHED','CANCELLING','DELIVERED') OR job_ref IS NOT NULL)
);
CREATE TRIGGER delivery_authorization_fixed BEFORE UPDATE OR DELETE ON vendor_delivery_requests
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

-- +goose StatementBegin
CREATE FUNCTION enforce_transport_update() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF (NEW.id,NEW.shipment_id,NEW.terms,NEW.digest) IS DISTINCT FROM
    (OLD.id,OLD.shipment_id,OLD.terms,OLD.digest)
    OR NEW.remote_version<OLD.remote_version
    OR (OLD.quote_ref IS NOT NULL AND OLD.quote_ref IS DISTINCT FROM NEW.quote_ref)
    OR (OLD.job_ref IS NOT NULL AND OLD.job_ref IS DISTINCT FROM NEW.job_ref)
    OR (OLD.fee_minor IS NOT NULL AND (NEW.fee_minor,NEW.quote_expiry) IS DISTINCT FROM (OLD.fee_minor,OLD.quote_expiry))
 THEN RAISE EXCEPTION 'transport terms are immutable'; END IF;
 IF NEW.state=OLD.state THEN
   IF (to_jsonb(NEW)-'next_attempt') IS DISTINCT FROM (to_jsonb(OLD)-'next_attempt')
   THEN RAISE EXCEPTION 'only a poll lease can change in place'; END IF;
 ELSIF NEW.version<>OLD.version+1 OR NOT (CASE OLD.state
   WHEN 'QUOTING' THEN NEW.state IN ('QUOTED','CANCELLED')
   WHEN 'QUOTED' THEN NEW.state IN ('BOOKING','BOOKED','CANCELLED')
   WHEN 'BOOKING' THEN NEW.state IN ('BOOKED','FAILED')
   WHEN 'BOOKED' THEN NEW.state IN ('DISPATCHED','DELIVERED','FAILED','CANCELLED','CANCELLING')
   WHEN 'CANCELLING' THEN NEW.state IN ('DISPATCHED','DELIVERED','FAILED','CANCELLED')
   WHEN 'DISPATCHED' THEN NEW.state IN ('DELIVERED','FAILED')
   ELSE false END)
 THEN RAISE EXCEPTION 'invalid transport transition'; END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER transport_transition BEFORE UPDATE ON vendor_transport_jobs
 FOR EACH ROW EXECUTE FUNCTION enforce_transport_update();

-- +goose Down
DROP TRIGGER transport_transition ON vendor_transport_jobs;
DROP FUNCTION enforce_transport_update();
DROP TRIGGER delivery_authorization_fixed ON vendor_delivery_requests;
ALTER TABLE vendor_transport_jobs DROP CONSTRAINT transport_binding;
