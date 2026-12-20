-- Register only unresolved origin references after both data checks. This
-- step never creates a principal, membership, property or canonical session.
BEGIN;
DO $require$
BEGIN
 IF (SELECT count(*) FROM po_import.source WHERE phase='SEALED') <> 2
    OR EXISTS (SELECT FROM po_import.failures WHERE NOT resolved)
 THEN RAISE EXCEPTION 'incomplete offline import'; END IF;
END
$require$;

INSERT INTO property_operations.account_origins(origin,source_account_id,state)
SELECT origin,source_account_id,state FROM po_import.account_refs
WHERE substring(source_account_id::text,15,1)='7'
ON CONFLICT (origin,source_account_id) DO NOTHING;

-- One immutable aggregate receipt per origin. Never copy source events to
-- the destination outbox or expose source IDs and credential metadata here.
INSERT INTO public.audit_events
(audit_id,occurred_at,service,action,actor_type,target_type,target_id,result,metadata)
SELECT s.audit_id,statement_timestamp(),'property-operations-service','origin.imported.v1',
       'SYSTEM','origin_snapshot',s.audit_id,'SUCCESS',
       jsonb_build_object('origin',s.origin,'manifest',s.manifest,'rows',sum(b.row_count),
                          'batches',count(*))
FROM po_import.source s JOIN po_import.batches b USING (origin)
GROUP BY s.audit_id,s.origin,s.manifest
ON CONFLICT (audit_id) DO NOTHING;
COMMIT;
