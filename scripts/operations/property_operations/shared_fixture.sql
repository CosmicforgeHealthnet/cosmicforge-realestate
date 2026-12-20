-- The two sources deliberately share event IDs and command keys.
INSERT INTO outbox_events(event_id,event_type,producer,aggregate_type,aggregate_id,subject,
 payload,occurred_at,lease_owner,lease_expires_at,published_at)
SELECT id::uuid,'fixture.changed.v1',:service,'property','01900000-0000-7000-8000-000000000004',
 'fixture.changed.v1',jsonb_build_object('origin',:service),now(),
 CASE WHEN pending THEN 'frozen-worker' END,CASE WHEN pending THEN now()+interval '1 hour' END,
 CASE WHEN NOT pending THEN now() END FROM (VALUES
 ('01900000-0000-7000-8000-000000000020',true),('01900000-0000-7000-8000-000000000021',false)) x(id,pending);
INSERT INTO processed_events(consumer,event_id,event_type)
VALUES('fixture-reader','01900000-0000-7000-8000-000000000021','fixture.changed.v1');
INSERT INTO idempotency_records(id,scope,caller_type,caller_id,idempotency_key,request_hash,status,
 locked_until,response_code,response_body,expires_at)
SELECT id::uuid,'legacy.update','USER','01900000-0000-7000-8000-000000000001',receipt,repeat('a',64),
 CASE WHEN pending THEN 'IN_PROGRESS' ELSE 'COMPLETED' END,
 CASE WHEN pending THEN now()+interval '1 hour' END,CASE WHEN NOT pending THEN 201 END,
 CASE WHEN NOT pending THEN convert_to(:service,'UTF8') END,now()+interval '1 day'
FROM (VALUES ('01900000-0000-7000-8000-000000000022','pending-key',true),
 ('01900000-0000-7000-8000-000000000023','committed-key',false)) x(id,receipt,pending);
