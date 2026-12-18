-- +goose Up
-- Project outcomes are derived, never asserted by a caller. The inspector
-- sees physical consumption, loss and returns separately from spend.
CREATE VIEW provider_project_outcomes AS
SELECT p.id,p.contract_id,p.source_domain,p.grant_id,p.contractor,p.inspector,p.digest,p.line_id,
 jsonb_build_object('line_id',p.line_id,'request_id',p.id,'amount_minor',p.committed,
 'received_orders',a.orders,'consumed',trim_scale(x.consumed)::text,
 'waste',trim_scale(x.waste)::text,'loss',trim_scale(x.loss)::text,'returned',trim_scale(x.returned)::text,
 'evidence_digest',x.evidence) payload
FROM project_supply_requests p
JOIN LATERAL (
 SELECT count(*) orders,sum(b.amount) total,sum(b.qty) quantity,bool_and(o.dispatched_at IS NOT NULL AND o.received=b.qty AND o.used=b.qty) complete
 FROM project_supply_orders o JOIN project_supply_offers b ON b.id=o.offer_id
 WHERE b.request_id=p.id AND o.expired_at IS NULL
) a ON a.total=p.committed AND a.quantity=p.qty AND a.complete
JOIN LATERAL (
 SELECT sum(CASE WHEN e.action='CONSUME' THEN e.qty ELSE 0 END) consumed,
 sum(CASE WHEN e.action='WASTE' THEN e.qty ELSE 0 END) waste,
 sum(CASE WHEN e.action='LOSS' THEN e.qty ELSE 0 END) loss,
 sum(CASE WHEN e.action='RETURN' THEN e.qty ELSE 0 END) returned,
 sum(CASE WHEN e.action='RECEIVE' THEN e.qty ELSE 0 END) received,
 encode(sha256(convert_to(jsonb_agg(jsonb_build_array(o.id,o.version,b.id,e.id,e.reference,e.action,e.qty,e.reason) ORDER BY o.id,e.id)::text,'UTF8')),'hex') evidence
 FROM project_supply_orders o JOIN project_supply_offers b ON b.id=o.offer_id
 JOIN project_site_entries e ON e.order_id=o.id
 WHERE b.request_id=p.id AND o.expired_at IS NULL
) x ON x.consumed>0 AND x.received=p.qty AND x.consumed+x.waste+x.loss+x.returned=p.qty
WHERE p.kind='MATERIAL' AND p.qty=p.allocated AND p.committed>0
UNION ALL
SELECT p.id,p.contract_id,p.source_domain,p.grant_id,p.contractor,p.inspector,p.digest,p.line_id,
 jsonb_build_object('line_id',p.line_id,'request_id',p.id,'amount_minor',p.committed,
 'booking_id',b.id,'evidence_digest',b.report_digest)
FROM project_supply_requests p JOIN artisan_job_requests j ON j.id=p.job_id AND j.buyer_ref=p.id AND j.state='ACCEPTED'
JOIN artisan_service_bookings b ON b.id=j.booking_id AND b.buyer_ref=p.id AND b.visit_state='COMPLETED'
JOIN artisan_visit_history h ON h.booking_id=b.id AND h.state='COMPLETED' AND h.action='accept' AND h.digest=b.report_digest
 AND h.actor_domain='professional-services' AND h.actor_ref=p.inspector
WHERE p.kind='TRADE' AND p.qty=p.allocated AND p.committed>0;

-- +goose Down
DROP VIEW provider_project_outcomes;
