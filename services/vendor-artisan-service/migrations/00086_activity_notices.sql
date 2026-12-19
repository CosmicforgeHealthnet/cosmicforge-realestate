-- +goose Up
-- Deduplicate on the immutable outbox event and recipient. Never copy
-- free text, destination addresses, links or incident data from the event.
CREATE TABLE provider_activity_notices(
 event_id uuid NOT NULL,
 recipient_id uuid NOT NULL REFERENCES domain_accounts(id),
 workspace_id uuid REFERENCES provider_workspaces(id),
 template_key text NOT NULL,
 category text NOT NULL CHECK(category IN ('ACCOUNT','ACTIVITY','TRANSACTIONAL','SECURITY')),
 state text NOT NULL DEFAULT 'PENDING' CHECK(state IN ('PENDING','ACCEPTED','SENT','PARTIAL','FAILED_FINAL','UNKNOWN','EXPIRED','EXHAUSTED','SUPPRESSED','INACTIVE')),
 decision text NOT NULL DEFAULT '',
 notification_id uuid UNIQUE,
 attempts integer NOT NULL DEFAULT 0,
 generation integer NOT NULL DEFAULT 1,
 polls integer NOT NULL DEFAULT 0,
 created_at timestamptz NOT NULL DEFAULT now(),
 expires_at timestamptz NOT NULL,
 next_attempt timestamptz DEFAULT now(),
 PRIMARY KEY(event_id,recipient_id),
 CHECK((state IN ('PENDING','ACCEPTED'))=(next_attempt IS NOT NULL))
);
CREATE INDEX provider_activity_next ON provider_activity_notices(next_attempt,event_id) WHERE next_attempt IS NOT NULL;
CREATE INDEX provider_activity_account ON provider_activity_notices(recipient_id,event_id DESC);
-- +goose StatementBegin
CREATE FUNCTION queue_provider_activity() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
 topic text;
 ws uuid;
 recipient uuid;
 booking uuid;
 category_name text;
 status text := NEW.payload->>'state';
BEGIN
 CASE NEW.event_type
 WHEN 'artisan.onboarding.submitted.v1','artisan.role.state_changed.v1','artisan.category.eligibility_changed.v1' THEN
   topic:='role'; ws:=(NEW.payload->>'workspace_id')::uuid;
 WHEN 'artisan.credential.updated.v1' THEN
   recipient:=NEW.aggregate_id; topic:='security';
 WHEN 'artisan.privacy.changed.v1' THEN
   SELECT owner_id INTO recipient FROM provider_privacy_requests WHERE id=NEW.aggregate_id;
   topic:='privacy';
 WHEN 'artisan.warehouse.transfer_changed.v1' THEN
   ws:=(NEW.payload->>'workspace_id')::uuid; topic:='stock';
 WHEN 'artisan.product_recall.changed.v1' THEN
   SELECT workspace_id INTO ws FROM vendor_products WHERE id=(NEW.payload->>'product_id')::uuid;
   topic:='recall';
 WHEN 'artisan.seller_order.updated.v1' THEN
   SELECT workspace_id INTO ws FROM vendor_seller_orders WHERE id=NEW.aggregate_id;
   topic:=CASE WHEN status='PAID' THEN 'payment' WHEN status='EXCEPTION' THEN 'dispute' ELSE 'order' END;
 WHEN 'artisan.invoice.issued.v1','artisan.obligation.changed.v1' THEN
   SELECT workspace_id INTO ws FROM provider_commercial_invoices WHERE id=NEW.aggregate_id;
   topic:='payment';
 WHEN 'artisan.shipment.changed.v1','artisan.return.changed.v1','artisan.product_warranty.changed.v1' THEN
   SELECT o.workspace_id INTO ws FROM vendor_shipments sh JOIN vendor_seller_orders o ON o.id=sh.order_id
     WHERE sh.id=(NEW.payload->>'shipment_id')::uuid;
   topic:=CASE NEW.event_type WHEN 'artisan.shipment.changed.v1' THEN 'delivery' WHEN 'artisan.product_warranty.changed.v1' THEN 'warranty' ELSE 'dispute' END;
 WHEN 'artisan.product_claim.changed.v1' THEN
   SELECT o.workspace_id INTO ws FROM vendor_product_warranties w JOIN vendor_shipments sh ON sh.id=w.shipment_id
     JOIN vendor_seller_orders o ON o.id=sh.order_id WHERE w.id=(NEW.payload->>'warranty_id')::uuid;
   topic:='warranty';
 WHEN 'artisan.production.completed.v1','artisan.production.started.v1' THEN
   SELECT workspace_id INTO ws FROM vendor_custom_orders WHERE id=NEW.aggregate_id;
   topic:='production';
 WHEN 'artisan.rental.state_changed.v1' THEN
   IF status NOT IN ('CONFIRMED','OVERDUE','BREAKDOWN','DISPUTED','REFUND_DUE','CANCELLED','CLOSED') THEN RETURN NEW; END IF;
   SELECT e.workspace_id INTO ws FROM vendor_rentals r JOIN vendor_equipment e ON e.id=r.equipment_id WHERE r.id=NEW.aggregate_id;
   topic:=CASE WHEN status='BREAKDOWN' THEN 'incident' WHEN status='DISPUTED' THEN 'dispute' ELSE 'rental' END;
 WHEN 'artisan.job_request.changed.v1' THEN
   IF status NOT IN ('ACCEPTED','CANCELLED','EXPIRED','WITHDRAWN') THEN RETURN NEW; END IF;
   SELECT s.workspace_id INTO ws FROM artisan_job_requests j JOIN artisan_services s ON s.id=j.service_id WHERE j.id=NEW.aggregate_id;
   topic:='quote';
 WHEN 'artisan.booking.changed.v1','artisan.visit.changed.v1' THEN
   IF status='HELD' THEN RETURN NEW; END IF;
   booking:=NEW.aggregate_id; topic:='job';
 WHEN 'artisan.occurrence.alert.v1','artisan.contract.changed.v1' THEN
   booking:=NEW.aggregate_id; topic:='recurring';
 WHEN 'artisan.workmanship.changed.v1' THEN
   booking:=(NEW.payload->>'booking_id')::uuid; topic:='warranty';
 WHEN 'artisan.workmanship_claim.changed.v1' THEN
   SELECT booking_id INTO booking FROM artisan_workmanship_warranties WHERE id=(NEW.payload->>'warranty_id')::uuid;
   topic:='warranty';
 WHEN 'artisan.incident.reported.v1' THEN
   SELECT workspace_id INTO ws FROM provider_feedback WHERE id=NEW.aggregate_id;
   topic:='incident';
 WHEN 'artisan.field.changed.v1' THEN
   IF NEW.payload->>'action'<>'STOPPED' THEN RETURN NEW; END IF;
   SELECT booking_id INTO booking FROM artisan_work_stops WHERE id=NEW.aggregate_id AND incident_id IS NULL;
   topic:='incident';
 WHEN 'artisan.claim.changed.v1' THEN
   SELECT f.workspace_id INTO ws FROM provider_insurance_claims c JOIN provider_feedback f ON f.id=c.incident_id WHERE c.id=NEW.aggregate_id;
   topic:='dispute';
 WHEN 'artisan.asset.serviced.v1' THEN
   IF status<>'DUE' THEN RETURN NEW; END IF;
   SELECT account_id INTO recipient FROM artisan_asset_service_refs WHERE id=NEW.aggregate_id;
   topic:='maintenance';
 ELSE RETURN NEW;
 END CASE;
 IF booking IS NOT NULL THEN
   SELECT s.workspace_id INTO ws FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id
     JOIN artisan_services s ON s.id=t.service_id WHERE b.id=booking;
 END IF;
 IF ws IS NOT NULL THEN
   SELECT account_id INTO recipient FROM provider_workspace_memberships WHERE workspace_id=ws AND membership='OWNER';
 END IF;
 IF recipient IS NULL THEN RETURN NEW; END IF;
 category_name:=CASE WHEN topic IN ('incident','security','recall') THEN 'SECURITY'
   WHEN topic IN ('maintenance','recurring','quote','production','stock') THEN 'ACTIVITY'
   WHEN topic IN ('privacy','role') THEN 'ACCOUNT' ELSE 'TRANSACTIONAL' END;
 INSERT INTO provider_activity_notices(event_id,workspace_id,recipient_id,template_key,category,expires_at)
 VALUES(NEW.event_id,ws,recipient,'artisan.provider_'||topic,category_name,NEW.created_at+CASE WHEN category_name='SECURITY' THEN interval '1 hour' ELSE interval '1 day' END)
 ON CONFLICT(event_id,recipient_id) DO NOTHING;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER provider_notice_command AFTER INSERT ON outbox_events FOR EACH ROW EXECUTE FUNCTION queue_provider_activity();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_activity_notices) THEN RAISE EXCEPTION 'retain notification requests and receipts'; END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER provider_notice_command ON outbox_events;
DROP FUNCTION queue_provider_activity();
DROP TABLE provider_activity_notices;
