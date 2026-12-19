-- +goose Up
-- Resolve recipients from the transaction's owned records. Never take
-- addresses, message bodies, or recipient identities from an event.
-- +goose StatementBegin
CREATE FUNCTION queue_provider_scoped_activity() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
 topic text;
 ws uuid;
 booking uuid;
 category_name text := 'TRANSACTIONAL';
BEGIN
 IF NEW.producer <> 'artisan-service' THEN RETURN NEW; END IF;
 CASE NEW.event_type
 WHEN 'artisan.product.changed.v1' THEN
   IF NEW.payload->>'state'='DRAFT' THEN RETURN NEW; END IF;
   SELECT workspace_id INTO ws FROM vendor_products WHERE id=NEW.aggregate_id AND state=NEW.payload->>'state';
   topic:='publication';
 WHEN 'artisan.service.published.v1','artisan.service.withdrawn.v1' THEN
   SELECT workspace_id INTO ws FROM artisan_services WHERE id=NEW.aggregate_id;
   topic:='publication';
 WHEN 'artisan.membership.changed.v1' THEN
   SELECT workspace_id INTO ws FROM provider_staff WHERE id=NEW.aggregate_id;
   topic:='staff'; category_name:='ACCOUNT';
 WHEN 'artisan.rfq.changed.v1' THEN
   SELECT workspace_id INTO ws FROM vendor_rfqs WHERE id=NEW.aggregate_id;
   IF NEW.payload->>'state'='OPEN' THEN
     INSERT INTO provider_activity_notices(event_id,recipient_id,workspace_id,template_key,category,expires_at)
     SELECT NEW.event_id,m.account_id,i.seller_id,'artisan.provider_rfq','ACTIVITY',least(r.deadline,NEW.created_at+interval '1 day')
     FROM vendor_rfqs r JOIN vendor_rfq_invitations i ON i.rfq_id=r.id
     JOIN provider_workspace_memberships m ON m.workspace_id=i.seller_id AND m.membership='OWNER'
     JOIN provider_role_grants g ON g.workspace_id=i.seller_id AND g.role='VENDOR' AND g.state='ACTIVE'
     WHERE r.id=NEW.aggregate_id AND r.state='OPEN' AND r.deadline>NEW.created_at
     ON CONFLICT(event_id,recipient_id) DO NOTHING;
   END IF;
   topic:='rfq'; category_name:='ACTIVITY';
 WHEN 'artisan.bid.changed.v1' THEN
   SELECT b.seller_id INTO ws FROM vendor_supplier_bids b WHERE b.id=NEW.aggregate_id;
   INSERT INTO provider_activity_notices(event_id,recipient_id,workspace_id,template_key,category,expires_at)
   SELECT NEW.event_id,m.account_id,r.workspace_id,'artisan.provider_rfq','ACTIVITY',NEW.created_at+interval '1 day'
   FROM vendor_supplier_bids b JOIN vendor_rfqs r ON r.id=b.rfq_id
   JOIN provider_workspace_memberships m ON m.workspace_id=r.workspace_id AND m.membership='OWNER'
   WHERE b.id=NEW.aggregate_id ON CONFLICT(event_id,recipient_id) DO NOTHING;
   topic:='rfq'; category_name:='ACTIVITY';
 -- The seller order event already covers a cancellation. Its line
 -- snapshots also contain unchanged siblings and must not send alerts.
 -- Urgent requests already have a dedicated short-lived alert using
 -- artisan.urgent_request, with one receipt per request and owner.
 WHEN 'artisan.field.changed.v1' THEN
   IF NEW.payload->>'action' IN ('MATCHED','DISMISSED') THEN
     SELECT g.booking_id INTO booking FROM artisan_field_records f JOIN artisan_field_grants g ON g.id=f.grant_id
     WHERE f.id=NEW.aggregate_id AND f.kind IN ('CHECK_IN','CHECK_OUT') AND f.status=NEW.payload->>'action';
     IF booking IS NULL THEN
       SELECT a.booking_id INTO booking FROM artisan_arrival_reports a JOIN artisan_arrival_decisions d USING(report_id)
       WHERE a.report_id=NEW.aggregate_id AND d.status=NEW.payload->>'action';
     END IF;
     topic:='attendance';
   ELSIF NEW.payload->>'action'='DEVICE_REVOKED' THEN
     SELECT booking_id INTO booking FROM artisan_field_grants WHERE id=NEW.aggregate_id AND revoked_at IS NOT NULL;
     topic:='security'; category_name:='SECURITY';
   ELSE RETURN NEW;
   END IF;
   SELECT s.workspace_id INTO ws FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id
   JOIN artisan_services s ON s.id=t.service_id WHERE b.id=booking;
 ELSE RETURN NEW;
 END CASE;
 IF ws IS NOT NULL THEN
   INSERT INTO provider_activity_notices(event_id,workspace_id,recipient_id,template_key,category,expires_at)
   SELECT NEW.event_id,ws,m.account_id,'artisan.provider_'||topic,category_name,
     NEW.created_at+CASE WHEN category_name='SECURITY' THEN interval '1 hour' ELSE interval '1 day' END
   FROM provider_workspace_memberships m WHERE m.workspace_id=ws AND m.membership='OWNER'
   ON CONFLICT(event_id,recipient_id) DO NOTHING;
 END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER provider_notice_scope AFTER INSERT ON outbox_events FOR EACH ROW
 EXECUTE FUNCTION queue_provider_scoped_activity();
-- +goose Down
DROP TRIGGER provider_notice_scope ON outbox_events;
DROP FUNCTION queue_provider_scoped_activity();
